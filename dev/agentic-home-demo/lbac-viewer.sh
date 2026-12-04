#!/usr/bin/env bash
# Creates the Viewer `dba-mysql`, whose access-control role only shows MySQL
# services, to check a shared answer from another user's point of view.
# Needs PMM_USER/PMM_PASSWORD of an admin and DBA_PASSWORD, the password of the
# new user. Safe to re-run.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "${HERE}/common.sh"

DBA_LOGIN="dba-mysql"
ROLE_TITLE="MySQL only"
ROLE_FILTER='{service_type="mysql"}'

# call METHOD PATH [stdin]
# Prints the response body, then the HTTP status on its own line. With a third
# argument "stdin" the JSON request body is read from stdin, so a secret in it
# never appears on a command line. The credentials go through curl -K.
call() {
  local method="$1" path="$2"
  local args=(-sk -w '\n%{http_code}' -X "$method")
  if [[ "${3:-}" == "stdin" ]]; then
    args+=(-H 'Content-Type: application/json' --data @-)
  fi
  curl "${args[@]}" -K <(printf 'user = "%s:%s"\n' "$PMM_USER" "$PMM_PASSWORD") "${PMM_URL}${path}"
}

# call_ok WHAT METHOD PATH [stdin]
# Sets BODY to the response body; stops with a message on a non-2xx status.
call_ok() {
  local what="$1" out status
  shift
  out=$(call "$@") || {
    echo "Could not reach ${PMM_URL} to ${what}" >&2
    exit 1
  }
  status="${out##*$'\n'}"
  BODY="${out%$'\n'*}"
  if [[ ! "$status" =~ ^2[0-9][0-9]$ ]]; then
    echo "Could not ${what}: HTTP ${status}: ${BODY}" >&2
    exit 1
  fi
}

# json_get JSON PYTHON_EXPR
# Evaluates PYTHON_EXPR with the parsed JSON as d and prints the result.
json_get() {
  printf '%s' "$1" | python3 -c 'import json, sys; d = json.load(sys.stdin); print('"$2"')'
}

# user_body prints the Grafana create-user JSON; the password comes from the environment.
user_body() {
  python3 -c '
import json, os, sys
print(json.dumps({"name": sys.argv[1], "login": sys.argv[1], "password": os.environ["DBA_PASSWORD"]}))
' "$DBA_LOGIN"
}

require_password() {
  if [[ -z "${DBA_PASSWORD:-}" ]]; then
    echo "DBA_PASSWORD is not set. Choose the password of ${DBA_LOGIN}, then run again:" >&2
    echo "  read -rs DBA_PASSWORD; export DBA_PASSWORD" >&2
    exit 1
  fi
}

enable_access_control() {
  echo "Turning on access control"
  call_ok "turn on access control" PUT /v1/server/settings stdin <<<'{"enable_access_control": true}'
}

# ensure_role sets ROLE_ID.
ensure_role() {
  call_ok "list the roles" GET /v1/accesscontrol/roles
  ROLE_ID=$(json_get "$BODY" "next((r['role_id'] for r in d.get('roles', []) if r['title'] == '${ROLE_TITLE}'), '')")
  if [[ -n "$ROLE_ID" ]]; then
    echo "Role '${ROLE_TITLE}' already exists (id ${ROLE_ID})"
    return
  fi
  echo "Creating role '${ROLE_TITLE}'"
  call_ok "create the role" POST /v1/accesscontrol/roles stdin <<<"$(python3 -c '
import json, sys
print(json.dumps({"title": sys.argv[1], "filter": sys.argv[2]}))
' "$ROLE_TITLE" "$ROLE_FILTER")"
  ROLE_ID=$(json_get "$BODY" "d['role_id']")
}

# lookup_user prints the Grafana user id, or nothing when the user does not exist.
lookup_user() {
  local out status
  out=$(call GET "/graph/api/users/lookup?loginOrEmail=${DBA_LOGIN}") || {
    echo "Could not reach ${PMM_URL} to look up ${DBA_LOGIN}" >&2
    exit 1
  }
  status="${out##*$'\n'}"
  BODY="${out%$'\n'*}"
  case "$status" in
    404) return 0 ;;
    2??) json_get "$BODY" "d['id']" ;;
    *)
      echo "Could not look up ${DBA_LOGIN}: HTTP ${status}: ${BODY}" >&2
      exit 1
      ;;
  esac
}

# ensure_user sets USER_ID.
ensure_user() {
  USER_ID=$(lookup_user)
  if [[ -n "$USER_ID" ]]; then
    echo "User ${DBA_LOGIN} already exists (id ${USER_ID})"
    return
  fi
  echo "Creating user ${DBA_LOGIN}"
  call_ok "create the user" POST /graph/api/admin/users stdin <<<"$(user_body)"
  USER_ID=$(json_get "$BODY" "d['id']")
}

assign_role() {
  echo "Assigning '${ROLE_TITLE}' to ${DBA_LOGIN}"
  call_ok "assign the role" POST /v1/accesscontrol/roles:assign stdin <<<"{\"role_ids\": [${ROLE_ID}], \"user_id\": ${USER_ID}}"
}

main() {
  require_password
  enable_access_control
  ensure_role
  ensure_user
  assign_role
  echo "Done: log in as ${DBA_LOGIN} to open a shared link"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
  main
fi
