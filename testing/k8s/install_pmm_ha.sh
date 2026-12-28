#!/bin/bash
# Install - or upgrade - PMM in HA mode on an existing Kubernetes cluster.
#
# One entry point for every platform QA runs HA on:
#   eks        EKS, as created by jenkins-pipelines pmm3-ha-eks
#   openshift  ROSA, as created by jenkins-pipelines pmm3-ha-rosa (kubectl only,
#              no oc binary needed)
#   lke        Linode LKE (PMM-14744)
#
# Acts on whatever KUBECONFIG points at: it never creates a cluster and never
# authenticates to one. `helm upgrade --install` throughout, so re-running with a
# different --image upgrades the release in place, and --charts picks which of the
# two charts a run touches.
#
# Install - both charts, the published pmm-ha, the newest released server image:
#   ./install_pmm_ha.sh --platform eks --external-access
#   ./install_pmm_ha.sh --platform lke --image percona/pmm-server:3.9.0
#   ./install_pmm_ha.sh --platform openshift --chart-branch main
#
# Upgrade in the order a real one happens - dependencies first, then the server,
#   ./install_pmm_ha.sh --platform openshift --charts deps --chart-branch main
#   ./install_pmm_ha.sh --platform openshift --charts pmm-ha --chart-branch main \
#       --image perconalab/pmm-server:3-dev-latest --external-access
#
# Upgrade the server image alone, holding the chart still at the installed version:
#   ./install_pmm_ha.sh --platform eks --charts pmm-ha --chart-version 1.6.1 \
#       --image perconalab/pmm-server:3-dev-latest
#
# Upgrade from a working checkout instead of a branch the script clones:
#   ./install_pmm_ha.sh --platform eks --charts pmm-ha --chart-dir ~/percona-helm-charts \
#       --image perconalab/pmm-server:3-dev-latest
#
# Backups (charts/pmm-ha/docs/pmm-backup.md) to an in-cluster MinIO, or to a bucket
# whose keys are in BACKUP_S3_ACCESS_KEY / BACKUP_S3_SECRET_KEY:
#   ./install_pmm_ha.sh --platform openshift --chart-branch main --backup-minio
#   ./install_pmm_ha.sh --platform eks --backup-s3-bucket pmm-ha-backups --backup-s3-region us-east-2
#
# A DR target for a cross-namespace restore, on the source's pmm-secret and reading
# the source's MinIO with the source's keys:
#   ./install_pmm_ha.sh --platform openshift --charts pmm-ha --namespace pmm-dr --release pmm-dr \
#       --pmm-secret-from pmm --backup-s3-bucket pmm-backups --backup-s3-provider Minio \
#       --backup-s3-endpoint http://pmm-backup-minio.pmm.svc.cluster.local:9000
#
# Through Argo CD instead of helm - eks only:
#   ./install_pmm_ha.sh --platform eks --install-method argocd --chart-branch main --external-access
#
# With no --image it installs the newest released percona/pmm-server tag, resolved
# from Docker Hub.

set -euo pipefail

PLATFORM="${PLATFORM:-}"
NAMESPACE="${NAMESPACE:-pmm}"
RELEASE="${RELEASE:-pmm-ha}"
DEPS_RELEASE="${DEPS_RELEASE:-pmm-operators}"
CHART_DIR="${CHART_DIR:-}"
# Same contract as k8s/pmm_helper.sh: "latest" is the published chart, anything
# else is a percona-helm-charts branch to clone.
CHART_BRANCH="${CHART_BRANCH:-${PMM_CHART_BRANCH:-latest}}"
CHART_REPO="${CHART_REPO:-https://github.com/percona/percona-helm-charts.git}"
# Empty means the pmm-ha branch; set after the flags are parsed.
DEPS_CHART_BRANCH="${DEPS_CHART_BRANCH:-}"
INSTALL_METHOD="${INSTALL_METHOD:-helm}"
ARGOCD_VERSION="${ARGOCD_VERSION:-v3.5.6}"
CLONE_PARENT="${CLONE_PARENT:-}"
CHART_VERSION="${CHART_VERSION:-}"
DEPS_CHART_VERSION="${DEPS_CHART_VERSION:-}"
IMAGE="${PMM_IMAGE:-}"
# An image or an external-access flag picked up from the environment is ambient -
# a caller exporting PMM_IMAGE for something else should not break a --charts deps
# run - so only an explicit flag is an error in a mode that cannot use it.
IMAGE_FROM_FLAG="false"
EXTERNAL_ACCESS_FROM_FLAG="false"
ADMIN_PASSWORD="${PMM_ADMIN_PASSWORD:-}"
EXTERNAL_ACCESS="${EXTERNAL_ACCESS:-false}"
CHARTS="${CHARTS:-all}"
TIMEOUT="${TIMEOUT:-15m}"
DEBUG_DIR="${DEBUG_DIR:-${PWD}/pmm-ha-debug}"
SUMMARY_FILE="${SUMMARY_FILE:-${PWD}/pmm-ha-summary.env}"
RELEASED_REPOSITORY="${RELEASED_REPOSITORY:-percona/pmm-server}"
# Operators report Ready before their admission webhooks hold a TLS cert, and the
# pmm-ha install then fails against a webhook that cannot serve. Only observed on
# OpenShift, hence the platform default.
WEBHOOK_SETTLE_SECONDS="${WEBHOOK_SETTLE_SECONDS:-}"
PMM_SECRET_FROM="${PMM_SECRET_FROM:-}"
BACKUP_MINIO="${BACKUP_MINIO:-false}"
BACKUP_S3_BUCKET="${BACKUP_S3_BUCKET:-}"
BACKUP_S3_ENDPOINT="${BACKUP_S3_ENDPOINT:-}"
BACKUP_S3_REGION="${BACKUP_S3_REGION:-us-east-1}"
BACKUP_S3_PROVIDER="${BACKUP_S3_PROVIDER:-AWS}"
BACKUP_FROM_FLAG="false"
EXTRA_SET=()

# pmm3-ha-eks / pmm3-ha-rosa already pass the image split in two, accept it as-is.
if [ -z "$IMAGE" ] && [ -n "${PMM_IMAGE_REPOSITORY:-}" ] && [ -n "${PMM_IMAGE_TAG:-}" ]; then
    IMAGE="${PMM_IMAGE_REPOSITORY}:${PMM_IMAGE_TAG}"
fi

PMM_SERVER_SELECTOR='app.kubernetes.io/component=pmm-server'
HAPROXY_SELECTOR='app.kubernetes.io/name=haproxy'
HAPROXY_SERVICE='pmm-ha-haproxy'
OPERATOR_NAMES=(victoria-metrics-operator altinity-clickhouse-operator pg-operator)
# The access-key / secret-key names are the chart's existingSecretKeys defaults.
BACKUP_SECRET='pmm-backup-s3'
MINIO_NAME='pmm-backup-minio'
MINIO_IMAGE='pgsty/minio:RELEASE.2026-08-04T00-00-00Z'
MC_IMAGE='pgsty/mc:RELEASE.2026-09-16T00-00-00Z'

usage() {
    echo "Installs or upgrades PMM HA on the cluster KUBECONFIG points at.

        Usage: install_pmm_ha.sh --platform <eks|openshift|lke> [options]

        --platform PLATFORM     required; eks, openshift or lke
        --namespace NS          namespace to install into (default: pmm)
        --release NAME          pmm-ha release name (default: pmm-ha)
        --deps-release NAME     pmm-ha-dependencies release name (default: pmm-operators)
        --chart-branch BRANCH   install the pmm-ha chart from this percona-helm-charts
                                branch, cloned into a temp dir (default: latest, which
                                is the published chart); OWNER:BRANCH clones OWNER's fork
        --deps-chart-branch BRANCH  install the pmm-ha-dependencies chart from this
                                percona-helm-charts branch (default: --chart-branch);
                                OWNER:BRANCH clones OWNER's fork
        --chart-dir DIR         install from a percona-helm-charts checkout you already
                                have, instead of cloning or using the published repo
        --chart-version VER     published pmm-ha chart version (default: latest); with
                                --install-method argocd, only without a chart branch
        --deps-chart-version VER published pmm-ha-dependencies chart version (default:
                                latest; argocd: only without a dependencies chart
                                branch). The two charts are versioned separately -
                                pmm-ha is on 1.6.x while the dependencies chart is
                                on 1.0.0 - so one version cannot pin both.
        --image REPO:TAG        PMM Server image; defaults to the newest released
                                ${RELEASED_REPOSITORY} tag on Docker Hub
        --admin-password PW     PMM admin password; generated when a new pmm-secret
                                is created and no password is given
        --external-access       expose HAProxy and wait for PMM to serve on it:
                                an NLB on eks, a LoadBalancer on lke, a Route on openshift
        --set KEY=VALUE         extra --set for the pmm-ha chart; repeatable
        --set-string KEY=VALUE  extra --set-string for the pmm-ha chart; repeatable
        --backup-s3-bucket B    enable backups (centralBackupStorage, s3 mode) into bucket
                                B; its keys are read from BACKUP_S3_ACCESS_KEY and
                                BACKUP_S3_SECRET_KEY into the $BACKUP_SECRET secret, or
                                that secret is kept when it already exists
        --backup-s3-endpoint URL S3-compatible endpoint; empty for AWS
        --backup-s3-region R    bucket region (default: us-east-1)
        --backup-s3-provider P  rclone provider: AWS, Minio, Ceph or Other (default: AWS)
        --backup-minio          enable backups to a MinIO this script deploys in the
                                namespace, bucket pmm-backups unless --backup-s3-bucket
        --pmm-secret-from NS    copy pmm-secret, and the $BACKUP_SECRET secret when
                                backups are on, from namespace NS before installing, as a
                                cross-namespace restore target needs the source's
        --install-method METHOD helm or argocd (default: helm). argocd installs Argo CD
                                and applies pmm-operators and pmm-ha Applications from
                                the charts: --chart-branch latest (the default) is the
                                published chart at --chart-version, a branch is cloned
                                from Git; eks only, and not with --charts, --chart-dir
                                or --pmm-secret-from. A published pmm-ha without
                                offlineRender.enabled is refused before any cluster
                                change
        --argocd-version VER    Argo CD release to install (default: v3.5.6)
        --clone-dir DIR         clone the chart branches under DIR and keep them,
                                instead of a temp dir removed on success
        --charts WHICH          which charts to install or upgrade (default: all)
                                  all     pmm-ha-dependencies, then pmm-ha
                                  deps    pmm-ha-dependencies only
                                  pmm-ha  pmm-ha only, on operators already there
        --timeout DURATION      helm, rollout and Argo CD Application timeout (default: 15m)
        --debug-dir DIR         diagnostics collected on failure (default: ./pmm-ha-debug)
        --summary-file PATH     credentials and URL (default: ./pmm-ha-summary.env)

        Every option also reads an env var: PLATFORM, NAMESPACE, RELEASE,
        DEPS_RELEASE, CHART_DIR, CHART_BRANCH (or PMM_CHART_BRANCH), CHART_REPO, CHART_VERSION, PMM_IMAGE (or
        DEPS_CHART_VERSION, PMM_IMAGE_REPOSITORY + PMM_IMAGE_TAG), PMM_ADMIN_PASSWORD,
        DEPS_CHART_BRANCH, INSTALL_METHOD, ARGOCD_VERSION, CLONE_PARENT, EXTERNAL_ACCESS, CHARTS, TIMEOUT, DEBUG_DIR, SUMMARY_FILE,
        RELEASED_REPOSITORY, BACKUP_S3_BUCKET, BACKUP_S3_ENDPOINT, BACKUP_S3_REGION,
        BACKUP_S3_PROVIDER, BACKUP_MINIO, PMM_SECRET_FROM.
        "
    exit 2
}

while [ $# -gt 0 ]; do
    case "$1" in
        --platform)        PLATFORM="$2"; shift 2 ;;
        --namespace)       NAMESPACE="$2"; shift 2 ;;
        --release)         RELEASE="$2"; shift 2 ;;
        --deps-release)    DEPS_RELEASE="$2"; shift 2 ;;
        --chart-branch)    CHART_BRANCH="$2"; shift 2 ;;
        --deps-chart-branch) DEPS_CHART_BRANCH="$2"; shift 2 ;;
        --chart-dir)       CHART_DIR="$2"; shift 2 ;;
        --chart-version)   CHART_VERSION="$2"; shift 2 ;;
        --deps-chart-version) DEPS_CHART_VERSION="$2"; shift 2 ;;
        --image)           IMAGE="$2"; IMAGE_FROM_FLAG="true"; shift 2 ;;
        --admin-password)  ADMIN_PASSWORD="$2"; shift 2 ;;
        --external-access) EXTERNAL_ACCESS="true"; EXTERNAL_ACCESS_FROM_FLAG="true"; shift ;;
        --set)             EXTRA_SET+=(--set "$2"); shift 2 ;;
        --set-string)      EXTRA_SET+=(--set-string "$2"); shift 2 ;;
        --backup-s3-bucket)   BACKUP_S3_BUCKET="$2"; BACKUP_FROM_FLAG="true"; shift 2 ;;
        --backup-s3-endpoint) BACKUP_S3_ENDPOINT="$2"; BACKUP_FROM_FLAG="true"; shift 2 ;;
        --backup-s3-region)   BACKUP_S3_REGION="$2"; BACKUP_FROM_FLAG="true"; shift 2 ;;
        --backup-s3-provider) BACKUP_S3_PROVIDER="$2"; BACKUP_FROM_FLAG="true"; shift 2 ;;
        --backup-minio)    BACKUP_MINIO="true"; BACKUP_FROM_FLAG="true"; shift ;;
        --pmm-secret-from) PMM_SECRET_FROM="$2"; shift 2 ;;
        --install-method)  INSTALL_METHOD="$2"; shift 2 ;;
        --argocd-version)  ARGOCD_VERSION="$2"; shift 2 ;;
        --clone-dir)       CLONE_PARENT="$2"; shift 2 ;;
        --charts)          CHARTS="$2"; shift 2 ;;
        --timeout)         TIMEOUT="$2"; shift 2 ;;
        --debug-dir)       DEBUG_DIR="$2"; shift 2 ;;
        --summary-file)    SUMMARY_FILE="$2"; shift 2 ;;
        -h|--help)         usage ;;
        *)                 echo "ERROR: unknown option '$1'" >&2; usage ;;
    esac
done

log() { echo "[pmm-ha] $*"; }
fail() { echo "ERROR: $*" >&2; exit 1; }

# Jenkins booleans arrive as true/1/yes depending on the caller.
normalize_bool() {
    case "$(echo "$1" | tr '[:upper:]' '[:lower:]')" in
        true|1|yes|y) echo "true" ;;
        *) echo "false" ;;
    esac
}
EXTERNAL_ACCESS="$(normalize_bool "$EXTERNAL_ACCESS")"
BACKUP_MINIO="$(normalize_bool "$BACKUP_MINIO")"

if [ "$BACKUP_MINIO" = "true" ]; then
    [ -z "$BACKUP_S3_ENDPOINT" ] || fail "--backup-minio points backups at its own MinIO; drop --backup-s3-endpoint."
    BACKUP_S3_BUCKET="${BACKUP_S3_BUCKET:-pmm-backups}"
    BACKUP_S3_ENDPOINT="http://${MINIO_NAME}.${NAMESPACE}.svc.cluster.local:9000"
    BACKUP_S3_PROVIDER="Minio"
fi
BACKUP_ENABLED="false"
if [ -n "$BACKUP_S3_BUCKET" ]; then
    BACKUP_ENABLED="true"
elif [ "$BACKUP_FROM_FLAG" = "true" ]; then
    fail "the --backup-s3-* options need --backup-s3-bucket, or --backup-minio."
fi

case "$CHARTS" in
    all)    INSTALL_DEPS="true";  INSTALL_PMM="true" ;;
    deps)   INSTALL_DEPS="true";  INSTALL_PMM="false" ;;
    pmm-ha) INSTALL_DEPS="false"; INSTALL_PMM="true" ;;
    *) fail "--charts must be all, deps or pmm-ha; got '$CHARTS'." ;;
esac

case "$PLATFORM" in
    eks|lke|openshift) ;;
    "") fail "--platform is required (eks, openshift or lke)." ;;
    *)  fail "unknown platform '$PLATFORM'; expected eks, openshift or lke." ;;
esac

case "$INSTALL_METHOD" in
    helm|argocd) ;;
    *) fail "--install-method must be helm or argocd; got '$INSTALL_METHOD'." ;;
esac

# The unparsed specs stay: argocd builds its repo URLs from them.
CHART_BRANCH_SPEC="$CHART_BRANCH"
DEPS_CHART_BRANCH_SPEC="${DEPS_CHART_BRANCH:-$CHART_BRANCH_SPEC}"
DEPS_CHART_BRANCH="$DEPS_CHART_BRANCH_SPEC"
DEPS_CHART_REPO="$CHART_REPO"
# GitHub labels a PR from a fork `owner:branch`, and that is what gets copied off the PR page.
if [[ "$CHART_BRANCH" == *:* ]]; then
    CHART_REPO="https://github.com/${CHART_BRANCH%%:*}/percona-helm-charts.git"
    CHART_BRANCH="${CHART_BRANCH#*:}"
fi
if [[ "$DEPS_CHART_BRANCH" == *:* ]]; then
    DEPS_CHART_REPO="https://github.com/${DEPS_CHART_BRANCH%%:*}/percona-helm-charts.git"
    DEPS_CHART_BRANCH="${DEPS_CHART_BRANCH#*:}"
fi
DEPS_SEPARATE="false"
if [ "$DEPS_CHART_REPO" != "$CHART_REPO" ] || [ "$DEPS_CHART_BRANCH" != "$CHART_BRANCH" ]; then
    DEPS_SEPARATE="true"
fi

CHART_HELM_REPO="https://percona.github.io/percona-helm-charts/"

chart_is_released() {
    [ "$1" = "latest" ]
}

# Prints the concrete published version of percona/<chart>; "" asks for the newest.
resolve_chart_version() {
    local chart="$1" version="$2" found
    found="$(helm search repo "percona/$chart" ${version:+--version "$version"} -o json)" \
        || fail "could not search $CHART_HELM_REPO for $chart."
    # A search for pmm-ha also matches pmm-ha-dependencies, so the name is compared whole.
    found="$(printf '%s' "$found" | jq -r --arg n "percona/$chart" '[.[] | select(.name == $n) | .version][0] // empty')" \
        || fail "could not read the search result for $chart."
    [ -n "$found" ] || fail "$chart ${version:-latest} is not published in $CHART_HELM_REPO"
    echo "$found"
}

if [ "$INSTALL_METHOD" = "argocd" ]; then
    [ "$PLATFORM" = "eks" ] || fail "argocd install method supports --platform eks only."
    [ "$CHARTS" = "all" ] || fail "--charts is not supported with --install-method argocd."
    [ -z "$CHART_DIR" ] || fail "--chart-dir is not supported with --install-method argocd."
    [ -z "$PMM_SECRET_FROM" ] || fail "--pmm-secret-from is not supported with --install-method argocd."
    # The chart names its objects after a release only when the name contains pmm-ha, and the
    # ignoreDifferences entries below assume it does.
    [[ "$RELEASE" == *pmm-ha* ]] || fail "--release must contain pmm-ha with --install-method argocd; got '$RELEASE'."
    chart_is_released "$CHART_BRANCH" || [ -z "$CHART_VERSION" ] \
        || fail "--chart-version applies to the released chart only; --chart-branch is '$CHART_BRANCH_SPEC'."
    chart_is_released "$DEPS_CHART_BRANCH" || [ -z "$DEPS_CHART_VERSION" ] \
        || fail "--deps-chart-version applies to the released chart only; --deps-chart-branch is '$DEPS_CHART_BRANCH_SPEC'."
    # The Application waits count it down in seconds.
    [[ "$TIMEOUT" =~ ^([0-9]+[hms])+$ ]] || fail "--timeout must be like 15m or 1h30m with --install-method argocd; got '$TIMEOUT'."
fi
if [ "$DEPS_SEPARATE" = "true" ]; then
    [ -z "$CHART_DIR" ] || fail "--deps-chart-branch and --chart-dir both name a chart source; pass one."
    [ "$INSTALL_METHOD" = "argocd" ] || { [ "$CHART_BRANCH" != "latest" ] && [ "$DEPS_CHART_BRANCH" != "latest" ]; } \
        || fail "--deps-chart-branch differs from --chart-branch, so both must be branches, not latest."
fi

for cmd in kubectl helm openssl; do
    command -v "$cmd" >/dev/null 2>&1 || fail "'$cmd' is not installed."
done
if [ "$EXTERNAL_ACCESS" = "true" ]; then
    command -v curl >/dev/null 2>&1 || fail "'curl' is not installed, needed by --external-access."
fi
if [ -n "$PMM_SECRET_FROM" ]; then
    command -v jq >/dev/null 2>&1 || fail "'jq' is not installed, needed by --pmm-secret-from."
    [ "$PMM_SECRET_FROM" != "$NAMESPACE" ] || fail "--pmm-secret-from names the namespace being installed into."
fi

if [ "$INSTALL_PMM" = "false" ]; then
    if [ -n "$IMAGE" ]; then
        [ "$IMAGE_FROM_FLAG" = "false" ] || fail "--image applies to the pmm-ha chart, which --charts $CHARTS does not install."
        log "WARNING: ignoring the image from the environment, --charts $CHARTS does not install pmm-ha"
        IMAGE=""
    fi

    if [ "$EXTERNAL_ACCESS" = "true" ]; then
        [ "$EXTERNAL_ACCESS_FROM_FLAG" = "false" ] || fail "--external-access applies to the pmm-ha chart, which --charts $CHARTS does not install."
        log "WARNING: ignoring external access from the environment, --charts $CHARTS does not install pmm-ha"
        EXTERNAL_ACCESS="false"
    fi

    if [ "$BACKUP_ENABLED" = "true" ]; then
        [ "$BACKUP_FROM_FLAG" = "false" ] || fail "backups are configured on the pmm-ha chart, which --charts $CHARTS does not install."
        log "WARNING: ignoring the backup settings from the environment, --charts $CHARTS does not install pmm-ha"
        BACKUP_ENABLED="false"
    fi
    [ -z "$PMM_SECRET_FROM" ] || fail "--pmm-secret-from applies to the pmm-ha chart, which --charts $CHARTS does not install."

    [ -z "$CHART_VERSION" ] || log "WARNING: --chart-version ignored, --charts $CHARTS does not install pmm-ha"
elif [ -n "$IMAGE" ]; then
    [[ "$IMAGE" == *:* ]] || fail "--image must be a repository:tag pair, got '$IMAGE'."
else
    for cmd in curl jq; do
        command -v "$cmd" >/dev/null 2>&1 || fail "'$cmd' is not installed, needed to resolve the latest released image."
    done
fi
if [ "$INSTALL_DEPS" = "false" ] && [ -n "$DEPS_CHART_VERSION" ]; then
    log "WARNING: --deps-chart-version ignored, --charts $CHARTS does not install the dependencies"
fi
if [ -n "$CHART_DIR" ] && [ ! -d "$CHART_DIR/charts/pmm-ha" ]; then
    fail "--chart-dir '$CHART_DIR' does not look like a percona-helm-charts checkout (no charts/pmm-ha)."
fi
if [ "$CHART_BRANCH" != "latest" ]; then
    [ -z "$CHART_DIR" ] || fail "--chart-branch and --chart-dir both name a chart source; pass one."
    command -v git >/dev/null 2>&1 || fail "'git' is not installed, needed to clone --chart-branch '$CHART_BRANCH'."
fi
if [ "$INSTALL_METHOD" = "argocd" ] && ! chart_is_released "$DEPS_CHART_BRANCH"; then
    command -v git >/dev/null 2>&1 || fail "'git' is not installed, needed to clone --deps-chart-branch '$DEPS_CHART_BRANCH'."
fi

PMM_CHART_SOURCE="git"
chart_is_released "$CHART_BRANCH" && PMM_CHART_SOURCE="released"
DEPS_CHART_SOURCE="git"
chart_is_released "$DEPS_CHART_BRANCH" && DEPS_CHART_SOURCE="released"
PMM_CHART_RESOLVED_VERSION=""
DEPS_CHART_RESOLVED_VERSION=""
if [ "$INSTALL_METHOD" = "argocd" ] && { [ "$PMM_CHART_SOURCE" = "released" ] || [ "$DEPS_CHART_SOURCE" = "released" ]; }; then
    command -v jq >/dev/null 2>&1 || fail "'jq' is not installed, needed to resolve the released chart versions."
    helm repo add percona "$CHART_HELM_REPO" --force-update >/dev/null \
        || fail "could not add the Helm repository $CHART_HELM_REPO."
    if [ "$PMM_CHART_SOURCE" = "released" ]; then
        PMM_CHART_RESOLVED_VERSION="$(resolve_chart_version pmm-ha "$CHART_VERSION")"
        # Without offlineRender the chart looks up pmm-secret while rendering, which Argo CD cannot do.
        pmm_values="$(helm show values percona/pmm-ha --version "$PMM_CHART_RESOLVED_VERSION")" \
            || fail "could not read the values of pmm-ha $PMM_CHART_RESOLVED_VERSION."
        grep -q '^offlineRender:' <<<"$pmm_values" \
            || fail "pmm-ha $PMM_CHART_RESOLVED_VERSION has no offlineRender.enabled, which --install-method argocd needs; pass a --chart-branch that has it."
    fi
    if [ "$DEPS_CHART_SOURCE" = "released" ]; then
        DEPS_CHART_RESOLVED_VERSION="$(resolve_chart_version pmm-ha-dependencies "$DEPS_CHART_VERSION")"
    fi
fi
if [ -z "$WEBHOOK_SETTLE_SECONDS" ]; then
    [ "$PLATFORM" = "openshift" ] && WEBHOOK_SETTLE_SECONDS=60 || WEBHOOK_SETTLE_SECONDS=0
fi

# Built before any cluster access: argocd print mode renders them too.
BACKUP_SET=()
if [ "$BACKUP_ENABLED" = "true" ]; then
    BACKUP_SET+=(
        --set centralBackupStorage.enabled=true
        --set centralBackupStorage.mode=s3
        --set-string "centralBackupStorage.s3.bucket=$BACKUP_S3_BUCKET"
        --set-string "centralBackupStorage.s3.region=$BACKUP_S3_REGION"
        --set-string "centralBackupStorage.s3.provider=$BACKUP_S3_PROVIDER"
        --set-string "centralBackupStorage.s3.existingSecret=$BACKUP_SECRET"
    )
    [ -z "$BACKUP_S3_ENDPOINT" ] || BACKUP_SET+=(--set-string "centralBackupStorage.s3.endpoint=$BACKUP_S3_ENDPOINT")
fi

# OpenShift already runs a node-exporter on host port 9100, so the bundled
# DaemonSet stays Pending forever and --wait would never return. The chart's own
# openshift mode scrapes the platform one instead. Placed before EXTRA_SET so
# --set still wins.
PLATFORM_SET=()
if [ "$PLATFORM" = "openshift" ]; then
    PLATFORM_SET+=(--set nodeExporter.mode=openshift --set prometheus-node-exporter.enabled=false)
fi

# Chart values, not a kubectl patch (PMM-15781); before EXTRA_SET so a user --set wins.
HAPROXY_SET=()
if [ "$EXTERNAL_ACCESS" = "true" ]; then
    case "$PLATFORM" in
        eks)
            HAPROXY_SET+=(
                --set haproxy.service.type=LoadBalancer
                --set-string 'haproxy.service.annotations.service\.beta\.kubernetes\.io/aws-load-balancer-type=nlb'
                --set-string 'haproxy.service.annotations.service\.beta\.kubernetes\.io/aws-load-balancer-scheme=internet-facing'
            )
            ;;
        lke)
            HAPROXY_SET+=(--set haproxy.service.type=LoadBalancer)
            ;;
    esac
fi

# Argo CD parameters are plain name/value pairs; a value that must stay a string
# (--set-string, and the image tags, which can look numeric) gets forceString.
yaml_quote() {
    local s="$1"
    printf "'%s'" "${s//\'/\'\'}"
}

argocd_repo_url() {
    local spec="$1" default_repo="${2:-$CHART_REPO}"
    if [[ "$spec" == *:* ]]; then
        echo "https://github.com/${spec%%:*}/percona-helm-charts.git"
    else
        echo "$default_repo"
    fi
}

argocd_revision() {
    echo "${1#*:}"
}

# <source> <chart> <resolved version> <branch spec> <default repo>
argocd_chart_source() {
    if [ "$1" = "released" ]; then
        printf "    repoURL: %s\n    chart: %s\n    targetRevision: %s" "$CHART_HELM_REPO" "$2" "$(yaml_quote "$3")"
    else
        printf "    repoURL: %s\n    targetRevision: %s\n    path: charts/%s" \
            "$(argocd_repo_url "$4" "$5")" "$(yaml_quote "$(argocd_revision "$4")")" "$2"
    fi
}

argocd_source_label() {
    if [ "$1" = "released" ]; then
        echo "released $2"
    else
        echo "branch $3"
    fi
}

argocd_param() {
    local name="$1" value="$2" force="$3"
    printf "        - name: %s\n          value: %s\n" "$(yaml_quote "$name")" "$(yaml_quote "$value")"
    [ "$force" != "true" ] || printf "          forceString: true\n"
}

# Splits one --set value where helm does: at commas neither escaped nor inside {}. Argo CD
# escapes the commas of each parameter value itself, except in a {} list.
split_set_arg() {
    local s="$1" part="" depth=0 c i
    for ((i = 0; i < ${#s}; i++)); do
        c="${s:i:1}"
        case "$c" in
            \\) part+="$c${s:i+1:1}"; i=$((i + 1)); continue ;;
            "{") depth=$((depth + 1)) ;;
            "}") depth=$((depth - 1)) ;;
            ,) if [ "$depth" -eq 0 ]; then printf '%s\n' "$part"; part=""; continue; fi ;;
        esac
        part+="$c"
    done
    printf '%s\n' "$part"
}

# Takes helm's own --set / --set-string argument list.
argocd_params_from_args() {
    local kind kv name force
    while [ $# -gt 0 ]; do
        kind="$1"
        while IFS= read -r kv; do
            name="${kv%%=*}"
            force="false"
            case "$kind" in
                --set-string) force="true" ;;
                *) case "$name" in image.repository|image.tag|*.image.tag) force="true" ;; esac ;;
            esac
            argocd_param "$name" "${kv#*=}" "$force"
        done < <(split_set_arg "$2")
        shift 2
    done
}

render_argocd_project() {
    local repos=""
    if [ "$PMM_CHART_SOURCE" = "git" ]; then
        repos="    - $(yaml_quote "$(argocd_repo_url "$CHART_BRANCH_SPEC")")"
    fi
    if [ "$PMM_CHART_SOURCE" = "released" ] || [ "$DEPS_CHART_SOURCE" = "released" ]; then
        repos="${repos:+$repos$'\n'}    - $(yaml_quote "$CHART_HELM_REPO")"
    fi
    cat <<PROJECT_EOF
apiVersion: argoproj.io/v1alpha1
kind: AppProject
metadata:
  name: pmm-ha
  namespace: argocd
spec:
  description: PMM HA
  sourceRepos:
$repos
  destinations:
    - server: https://kubernetes.default.svc
      namespace: $(yaml_quote "$NAMESPACE")
  clusterResourceWhitelist:
    - group: '*'
      kind: '*'
PROJECT_EOF
}

render_argocd_deps_app() {
    cat <<DEPS_APP_EOF
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: $(yaml_quote "$DEPS_RELEASE")
  namespace: argocd
spec:
  project: default
  source:
$(argocd_chart_source "$DEPS_CHART_SOURCE" pmm-ha-dependencies "$DEPS_CHART_RESOLVED_VERSION" "$DEPS_CHART_BRANCH_SPEC" "$DEPS_CHART_REPO")
    helm:
      releaseName: $(yaml_quote "$DEPS_RELEASE")
      parameters:
$(argocd_param victoria-metrics-operator.admissionWebhooks.enabled false false)
  destination:
    server: https://kubernetes.default.svc
    namespace: $(yaml_quote "$NAMESPACE")
  syncPolicy:
    automated:
      prune: true
      selfHeal: true
    syncOptions:
      - CreateNamespace=true
      - ServerSideApply=true
DEPS_APP_EOF
}

render_argocd_pmm_app() {
    local params
    params="$(
        argocd_param offlineRender.enabled true false
        argocd_param tls.secretFormat kubernetes.io/tls false
        argocd_param victoriaMetrics.vmagent.scrapeApiserver false false
        if [ "$EXTERNAL_ACCESS" = "true" ]; then
            argocd_param haproxy.service.type LoadBalancer false
            argocd_param 'haproxy.service.annotations.service\.beta\.kubernetes\.io/aws-load-balancer-type' nlb false
            argocd_param 'haproxy.service.annotations.service\.beta\.kubernetes\.io/aws-load-balancer-scheme' internet-facing false
        fi
        argocd_params_from_args \
            --set secret.create=false \
            --set secret.name=pmm-secret \
            --set "image.repository=${IMAGE%:*}" \
            --set "image.tag=${IMAGE##*:}" \
            --set-string pmmEnv.PMM_DEV_TELEMETRY_DISABLE_SEND=1 \
            ${PLATFORM_SET[@]+"${PLATFORM_SET[@]}"} \
            ${BACKUP_SET[@]+"${BACKUP_SET[@]}"} ${EXTRA_SET[@]+"${EXTRA_SET[@]}"}
    )"
    cat <<PMM_APP_EOF
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: $(yaml_quote "$RELEASE")
  namespace: argocd
spec:
  project: pmm-ha
  source:
$(argocd_chart_source "$PMM_CHART_SOURCE" pmm-ha "$PMM_CHART_RESOLVED_VERSION" "$CHART_BRANCH_SPEC" "$CHART_REPO")
    helm:
      releaseName: $(yaml_quote "$RELEASE")
      parameters:
$params
  destination:
    server: https://kubernetes.default.svc
    namespace: $(yaml_quote "$NAMESPACE")
  syncPolicy:
    automated:
      prune: true
      selfHeal: true
    syncOptions:
      - SkipDryRunOnMissingResource=true
      - RespectIgnoreDifferences=true
    retry:
      limit: 5
      backoff:
        duration: 10s
        factor: 2
        maxDuration: 3m
  ignoreDifferences:
    - group: apps
      kind: StatefulSet
      name: $(yaml_quote "$RELEASE")
      managedFieldsManagers: [pmm-backup]
    - group: operator.victoriametrics.com
      kind: VMCluster
      name: $(yaml_quote "${RELEASE}-vmcluster")
      managedFieldsManagers: [pmm-backup]
PMM_APP_EOF
}

render_argocd_manifests() {
    case "${1:-all}" in
        all)  render_argocd_project; echo "---"; render_argocd_deps_app; echo "---"; render_argocd_pmm_app ;;
        deps) render_argocd_deps_app ;;
        pmm)  render_argocd_project; echo "---"; render_argocd_pmm_app ;;
        *) fail "render_argocd_manifests takes all, deps or pmm; got '$1'." ;;
    esac
}

if [ "$INSTALL_METHOD" = "argocd" ] && [ "${ARGOCD_PRINT_MANIFESTS:-}" = "1" ]; then
    [ -n "$IMAGE" ] || fail "ARGOCD_PRINT_MANIFESTS needs --image."
    render_argocd_manifests all
    exit 0
fi

kubectl version -o json >/dev/null 2>&1 || fail "kubectl cannot reach a cluster; check KUBECONFIG."

dump_diagnostics() {
    mkdir -p "$DEBUG_DIR"
    log "Collecting diagnostics into $DEBUG_DIR"
    kubectl get pods -n "$NAMESPACE" -o wide >"$DEBUG_DIR/pods.txt" 2>&1 || true
    kubectl get events -n "$NAMESPACE" --sort-by=.metadata.creationTimestamp >"$DEBUG_DIR/events.txt" 2>&1 || true
    kubectl describe pods -n "$NAMESPACE" >"$DEBUG_DIR/describe.txt" 2>&1 || true
    kubectl get statefulset,deployment,svc -n "$NAMESPACE" -o yaml >"$DEBUG_DIR/workloads.yaml" 2>&1 || true

    for pod in $(kubectl get pods -n "$NAMESPACE" --no-headers -o custom-columns=:metadata.name 2>/dev/null); do
        for container in $(kubectl get pod "$pod" -n "$NAMESPACE" -o jsonpath='{.spec.containers[*].name}' 2>/dev/null); do
            kubectl logs "$pod" -n "$NAMESPACE" -c "$container" --tail=200 >"$DEBUG_DIR/${pod}-${container}.log" 2>&1 || true
        done
    done

    if [ "$INSTALL_METHOD" = "argocd" ]; then
        kubectl get applications,appprojects -n argocd -o yaml >"$DEBUG_DIR/argocd-applications.yaml" 2>&1 || true
        kubectl logs statefulset/argocd-application-controller -n argocd --tail=500 >"$DEBUG_DIR/argocd-application-controller.log" 2>&1 || true
        kubectl logs deploy/argocd-repo-server -n argocd --tail=500 >"$DEBUG_DIR/argocd-repo-server.log" 2>&1 || true
    fi
}
DIAGNOSTICS_ENABLED="false"

on_exit() {
    local rc=$?

    if [ "$rc" -ne 0 ] && [ "$DIAGNOSTICS_ENABLED" = "true" ]; then
        dump_diagnostics
    fi

    if [ "$rc" -eq 0 ]; then
        [ -n "$CLONE_PARENT" ] || rm -rf "${CLONE_DIR:-}" "${DEPS_CLONE_DIR:-}"
        rm -rf "${PATCH_DIR:-}"
    fi

    exit "$rc"
}
trap on_exit EXIT

# Docker Hub is the source of truth for "released": the newest <major>.<minor>.<patch>
# tag, which skips `latest`, `3` and any suffixed variant.
latest_released_image() {
    local response tag

    response="$(curl -fsSL --retry 3 --retry-delay 5 \
        "https://registry.hub.docker.com/v2/repositories/${RELEASED_REPOSITORY}/tags?page_size=100&ordering=last_updated")" \
        || fail "could not reach Docker Hub to resolve the latest released ${RELEASED_REPOSITORY} tag."

    tag="$(echo "$response" | jq -r '.results[].name' \
        | grep -E '^[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n1 || true)"
    [ -n "$tag" ] || fail "Docker Hub returned no released ${RELEASED_REPOSITORY} tag to install."

    echo "${RELEASED_REPOSITORY}:${tag}"
}

# `helm list` reports the chart as `<name>-<version>`.
release_chart() {
    helm list --namespace "$NAMESPACE" --filter "^${1}$" -o json \
        | tr ',' '\n' | sed -n 's/.*"chart":"\([^"]*\)".*/\1/p'
}

# Argo CD keeps no Helm release; it renders the cloned branch, so its Chart.yaml says what runs.
chart_yaml_version() {
    local name version
    name="$(sed -n 's/^name:[[:space:]]*//p' "$1/Chart.yaml" | tr -d "\"' ")"
    version="$(sed -n 's/^version:[[:space:]]*//p' "$1/Chart.yaml" | tr -d "\"' ")"
    echo "${name}-${version}"
}

write_summary() {
    {
        echo "platform=$PLATFORM"
        echo "namespace=$NAMESPACE"
        echo "charts=$CHARTS"
        echo "chart_source=$CHART_SOURCE"

        if [ "$INSTALL_DEPS" = "true" ]; then
            echo "deps_release=$DEPS_RELEASE"
            if [ "$INSTALL_METHOD" = "argocd" ] && [ "$DEPS_CHART_SOURCE" = "released" ]; then
                echo "deps_chart=pmm-ha-dependencies-$DEPS_CHART_RESOLVED_VERSION"
            elif [ "$INSTALL_METHOD" = "argocd" ]; then
                echo "deps_chart=$(chart_yaml_version "$DEPS_CHART_PATH")"
            else
                echo "deps_chart=$(release_chart "$DEPS_RELEASE")"
            fi
        fi

        if [ "$INSTALL_PMM" = "true" ]; then
            echo "release=$RELEASE"
            echo "chart=$RELEASE_CHART"
            echo "image=$IMAGE"
            echo "url=${PMM_URL:-<no external access>}"
            [ -n "${LINODE_HOST:-}" ] && echo "linode_host=$LINODE_HOST"
            echo "backup_enabled=$BACKUP_ENABLED"
            if [ "$BACKUP_ENABLED" = "true" ]; then
                echo "backup_s3_bucket=$BACKUP_S3_BUCKET"
                echo "backup_s3_endpoint=${BACKUP_S3_ENDPOINT:-<aws>}"
                echo "backup_s3_prefix=$NAMESPACE/$RELEASE"
            fi

            if [ "$SECRET_CREATED" = "true" ]; then
                echo "pmm_admin_password=$ADMIN_PASSWORD"
                if [ "$INSTALL_METHOD" = "argocd" ]; then
                    echo "clickhouse_datasource_password=$CH_DS_PASSWORD"
                else
                    echo "postgres_password=$PG_PASSWORD"
                    echo "grafana_password=$GF_PASSWORD"
                fi
                echo "clickhouse_password=$CH_PASSWORD"
                echo "victoriametrics_password=$VM_PASSWORD"
            else
                echo "pmm_admin_password=<kept from the existing pmm-secret>"
            fi
        fi

        if [ "$INSTALL_METHOD" = "argocd" ]; then
            echo "install_method=$INSTALL_METHOD"
            echo "argocd_version=$ARGOCD_VERSION"
            echo "argocd_apps=$DEPS_RELEASE,$RELEASE"
            echo "chart_version=$PMM_CHART_RESOLVED_VERSION"
            echo "deps_chart_source=$DEPS_CHART_SOURCE"
            echo "deps_chart_version=$DEPS_CHART_RESOLVED_VERSION"
            [ -z "$CLONE_PARENT" ] || echo "deps_chart_dir=$DEPS_CHART_PATH"
        fi
    } >"$SUMMARY_FILE"
    chmod 600 "$SUMMARY_FILE"
}

# This API server drops long-lived connections mid-wait ("http2: client connection
# lost"); jenkins-pipelines hit the same thing and added retries in PMM-15367.
retry() {
    local attempts=3 attempt=1

    until "$@"; do
        [ "$attempt" -lt "$attempts" ] || return 1
        log "retrying (${attempt}/${attempts}): $*"
        attempt=$(( attempt + 1 ))
        sleep 10
    done
}

random_password() {
    # cut, not `head -c`: head closes the pipe early, which trips pipefail.
    openssl rand -base64 48 | tr -dc 'a-zA-Z0-9' | cut -c1-24
}

# `kubectl wait -l` fails outright on an empty match, and a pod is not there the
# instant helm returns, so wait for it to exist before waiting for Ready.
wait_for_pods_ready() {
    local selector="$1" what="$2" deadline
    deadline=$(( $(date +%s) + 600 ))

    until kubectl get pod -l "$selector" -n "$NAMESPACE" --no-headers 2>/dev/null | grep -q .; do
        [ "$(date +%s)" -lt "$deadline" ] || fail "no pod matching '$selector' appeared within 10m ($what)."
        sleep 5
    done

    retry kubectl wait --for=condition=ready pod -l "$selector" -n "$NAMESPACE" --timeout="$TIMEOUT"
}

# Copies a secret from --pmm-secret-from, returning 1 if the source has none. A source that
# cannot be read fails rather than passing for a missing one, which would get fresh keys.
copy_source_secret() {
    local name="$1" source

    source="$(kubectl get secret "$name" -n "$PMM_SECRET_FROM" --ignore-not-found -o json)" \
        || fail "could not read $name from namespace $PMM_SECRET_FROM."
    [ -n "$source" ] || return 1

    if kubectl get secret "$name" -n "$NAMESPACE" >/dev/null 2>&1; then
        [ "$(kubectl get secret "$name" -n "$NAMESPACE" -o json | jq -S -c '.data')" = "$(echo "$source" | jq -S -c '.data')" ] \
            || fail "$NAMESPACE already holds a $name that differs from the one in $PMM_SECRET_FROM; it can only be copied before the first install."
        log "The $name in $NAMESPACE already matches $PMM_SECRET_FROM"
        return 0
    fi

    echo "$source" \
        | jq --arg ns "$NAMESPACE" '{apiVersion, kind, type, data, metadata: {name: .metadata.name, namespace: $ns}}' \
        | kubectl apply -f -
    log "Copied $name from $PMM_SECRET_FROM into $NAMESPACE"
}

ensure_backup_secret() {
    local access_key="${BACKUP_S3_ACCESS_KEY:-}" secret_key="${BACKUP_S3_SECRET_KEY:-}"

    if [ -z "$access_key" ] || [ -z "$secret_key" ]; then
        if kubectl get secret "$BACKUP_SECRET" -n "$NAMESPACE" >/dev/null 2>&1; then
            log "Keeping the $BACKUP_SECRET secret already in $NAMESPACE"
            return 0
        fi
        if [ -n "$PMM_SECRET_FROM" ] && copy_source_secret "$BACKUP_SECRET"; then
            return 0
        fi
        [ "$BACKUP_MINIO" = "true" ] \
            || fail "backups to $BACKUP_S3_BUCKET need BACKUP_S3_ACCESS_KEY and BACKUP_S3_SECRET_KEY, or a $BACKUP_SECRET secret already in $NAMESPACE."
        access_key="$(random_password)"
        secret_key="$(random_password)"
    fi

    kubectl create secret generic "$BACKUP_SECRET" -n "$NAMESPACE" \
        --from-literal=access-key="$access_key" \
        --from-literal=secret-key="$secret_key" \
        --dry-run=client -o yaml | kubectl apply -f -
}

# The backup keys double as MinIO's root credentials.
deploy_minio() {
    local pinned_ids=''

    # restricted-v2 assigns the uid and fsGroup itself and refuses pinned ones.
    [ "$PLATFORM" = "openshift" ] || pinned_ids=$'\n        runAsUser: 1000\n        runAsGroup: 1000\n        fsGroup: 1000'

    log "Deploying MinIO as $MINIO_NAME, bucket $BACKUP_S3_BUCKET"
    kubectl apply -f - <<MINIO_EOF
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: ${MINIO_NAME}
  namespace: ${NAMESPACE}
  labels:
    app.kubernetes.io/name: ${MINIO_NAME}
spec:
  accessModes: [ReadWriteOnce]
  resources:
    requests:
      storage: 20Gi
---
apiVersion: v1
kind: Service
metadata:
  name: ${MINIO_NAME}
  namespace: ${NAMESPACE}
  labels:
    app.kubernetes.io/name: ${MINIO_NAME}
spec:
  selector:
    app.kubernetes.io/name: ${MINIO_NAME}
  ports:
    - name: s3
      port: 9000
      targetPort: 9000
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: ${MINIO_NAME}
  namespace: ${NAMESPACE}
  labels:
    app.kubernetes.io/name: ${MINIO_NAME}
spec:
  replicas: 1
  strategy:
    type: Recreate
  selector:
    matchLabels:
      app.kubernetes.io/name: ${MINIO_NAME}
  template:
    metadata:
      labels:
        app.kubernetes.io/name: ${MINIO_NAME}
    spec:
      securityContext:
        runAsNonRoot: true
        seccompProfile:
          type: RuntimeDefault${pinned_ids}
      containers:
        - name: minio
          image: ${MINIO_IMAGE}
          args: [server, /data, --certs-dir, /tmp/certs]
          env:
            - name: HOME
              value: /tmp
            - name: MINIO_ROOT_USER
              valueFrom:
                secretKeyRef: {name: ${BACKUP_SECRET}, key: access-key}
            - name: MINIO_ROOT_PASSWORD
              valueFrom:
                secretKeyRef: {name: ${BACKUP_SECRET}, key: secret-key}
          ports:
            - name: s3
              containerPort: 9000
          readinessProbe:
            httpGet:
              path: /minio/health/ready
              port: 9000
          resources:
            requests:
              cpu: 100m
              memory: 256Mi
            limits:
              cpu: "1"
              memory: 2Gi
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: data
              mountPath: /data
            - name: tmp
              mountPath: /tmp
      volumes:
        - name: data
          persistentVolumeClaim:
            claimName: ${MINIO_NAME}
        - name: tmp
          emptyDir: {}
MINIO_EOF
    retry kubectl rollout status deployment/"$MINIO_NAME" -n "$NAMESPACE" --timeout="$TIMEOUT"

    # A Job's pod template is immutable, so a re-run replaces it.
    kubectl delete job "${MINIO_NAME}-bucket" -n "$NAMESPACE" --ignore-not-found
    kubectl apply -f - <<BUCKET_EOF
apiVersion: batch/v1
kind: Job
metadata:
  name: ${MINIO_NAME}-bucket
  namespace: ${NAMESPACE}
spec:
  backoffLimit: 5
  template:
    spec:
      restartPolicy: Never
      securityContext:
        runAsNonRoot: true
        seccompProfile:
          type: RuntimeDefault${pinned_ids}
      containers:
        - name: mc
          image: ${MC_IMAGE}
          command: [sh, -c, "mc --config-dir /tmp/mc mb --ignore-existing minio/${BACKUP_S3_BUCKET}"]
          env:
            - name: ACCESS_KEY
              valueFrom:
                secretKeyRef: {name: ${BACKUP_SECRET}, key: access-key}
            - name: SECRET_KEY
              valueFrom:
                secretKeyRef: {name: ${BACKUP_SECRET}, key: secret-key}
            - name: MC_HOST_minio
              value: http://\$(ACCESS_KEY):\$(SECRET_KEY)@${MINIO_NAME}:9000
          securityContext:
            allowPrivilegeEscalation: false
            capabilities:
              drop: [ALL]
          volumeMounts:
            - name: tmp
              mountPath: /tmp
      volumes:
        - name: tmp
          emptyDir: {}
BUCKET_EOF
    kubectl wait --for=condition=complete job/"${MINIO_NAME}-bucket" -n "$NAMESPACE" --timeout=5m \
        || fail "could not create bucket $BACKUP_S3_BUCKET in MinIO: $(kubectl logs job/"${MINIO_NAME}-bucket" -n "$NAMESPACE" 2>&1 | tail -5)"
}

# Not `rollout status`: it refuses the OnDelete StatefulSets (vmstorage, vmselect, PostgreSQL).
statefulsets_not_rolled() {
    local rows

    rows="$(kubectl get statefulsets -n "$NAMESPACE" --no-headers -o custom-columns='NAME:.metadata.name,GEN:.metadata.generation,OBSERVED:.status.observedGeneration,DESIRED:.spec.replicas,UPDATED:.status.updatedReplicas,READY:.status.readyReplicas')" \
        || { echo "<kubectl get statefulsets failed>"; return 0; }

    echo "$rows" | awk '$3 != $2 || $5 + 0 != $4 || $6 + 0 != $4 { print $1 }'
}

wait_for_statefulsets_rolled() {
    local pending deadline
    deadline=$(( $(date +%s) + 900 ))

    until pending="$(statefulsets_not_rolled)"; [ -z "$pending" ]; do
        [ "$(date +%s)" -lt "$deadline" ] || fail "StatefulSets still rolling out after 15m: $(echo "$pending" | tr '\n' ' ')"
        sleep 15
    done
}

# Rotating these on an existing cluster would break PG, ClickHouse and VM, which
# still hold the old ones - so an existing secret is kept, never overwritten.
# With offlineRender.enabled the PostgreSQL operator generates the PG and Grafana passwords,
# and the Grafana ClickHouse data source password is read from here instead.
ensure_pmm_secret() {
    local mode_keys=()

    SECRET_CREATED="false"
    if kubectl get secret pmm-secret -n "$NAMESPACE" >/dev/null 2>&1; then
        log "Keeping the pmm-secret already in $NAMESPACE"
        [ -n "$ADMIN_PASSWORD" ] && log "WARNING: --admin-password ignored, pmm-secret already exists"
        ADMIN_PASSWORD=""
        return 0
    fi

    [ -n "$ADMIN_PASSWORD" ] || ADMIN_PASSWORD="$(random_password)"
    if [ "$INSTALL_METHOD" = "argocd" ]; then
        CH_DS_PASSWORD="$(random_password)"
        mode_keys=(--from-literal=PMM_CLICKHOUSE_DATASOURCE_PASSWORD="$CH_DS_PASSWORD")
    else
        PG_PASSWORD="$(random_password)"
        GF_PASSWORD="$(random_password)"
        mode_keys=(--from-literal=PG_PASSWORD="$PG_PASSWORD" --from-literal=GF_PASSWORD="$GF_PASSWORD")
    fi
    CH_PASSWORD="$(random_password)"
    VM_PASSWORD="$(random_password)"

    kubectl create secret generic pmm-secret -n "$NAMESPACE" \
        --from-literal=PMM_ADMIN_PASSWORD="$ADMIN_PASSWORD" \
        --from-literal=GF_SECURITY_ADMIN_PASSWORD="$ADMIN_PASSWORD" \
        "${mode_keys[@]}" \
        --from-literal=PMM_CLICKHOUSE_USER="clickhouse_pmm" \
        --from-literal=PMM_CLICKHOUSE_PASSWORD="$CH_PASSWORD" \
        --from-literal=PMM_HA_VM_USERNAME="victoriametrics_pmm" \
        --from-literal=PMM_HA_VM_PASSWORD="$VM_PASSWORD" \
        --dry-run=client -o yaml | kubectl apply -f -
    SECRET_CREATED="true"
    log "Created pmm-secret in $NAMESPACE"
}

# With offlineRender.enabled the chart generates no HAProxy certificate; tls.secretFormat
# kubernetes.io/tls reads this one.
ensure_haproxy_tls_secret() {
    local tls_dir out

    if kubectl get secret haproxy-tls-secret -n "$NAMESPACE" >/dev/null 2>&1; then
        log "Keeping the haproxy-tls-secret already in $NAMESPACE"
        return 0
    fi

    tls_dir="$(mktemp -d)"
    out="$(openssl req -x509 -newkey rsa:2048 -nodes -days 30 -subj /CN=pmm-ha \
        -keyout "$tls_dir/tls.key" -out "$tls_dir/tls.crt" 2>&1)" \
        || { rm -rf "$tls_dir"; fail "could not generate the HAProxy certificate: $out"; }
    kubectl create secret tls haproxy-tls-secret -n "$NAMESPACE" \
        --cert="$tls_dir/tls.crt" --key="$tls_dir/tls.key" \
        --dry-run=client -o yaml | kubectl apply -f -
    rm -rf "$tls_dir"
    log "Created haproxy-tls-secret in $NAMESPACE"
}

# What the chart README asks for before the first sync.
create_gitops_secrets() {
    ensure_pmm_secret
    ensure_haproxy_tls_secret
    if [ "$BACKUP_ENABLED" = "true" ]; then
        ensure_backup_secret
        [ "$BACKUP_MINIO" = "false" ] || deploy_minio
    fi
}

# --force-conflicts lets a re-run take back fields an earlier install owns.
install_argocd() {
    local url="https://raw.githubusercontent.com/argoproj/argo-cd/${ARGOCD_VERSION}/manifests/install.yaml" workload

    log "Installing Argo CD $ARGOCD_VERSION"
    kubectl create namespace argocd --dry-run=client -o yaml | kubectl apply -f -
    retry kubectl apply -n argocd --server-side --force-conflicts -f "$url" \
        || fail "could not apply $url."
    retry kubectl wait --for=condition=established --timeout="$TIMEOUT" \
        crd/applications.argoproj.io crd/appprojects.argoproj.io \
        || fail "the Argo CD Application and AppProject CRDs were not established within $TIMEOUT."
    for workload in deploy/argocd-repo-server statefulset/argocd-application-controller; do
        retry kubectl -n argocd rollout status "$workload" --timeout="$TIMEOUT" \
            || fail "Argo CD $workload did not roll out within $TIMEOUT."
    done
}

duration_seconds() {
    local rest="$1" total=0

    while [[ "$rest" =~ ^([0-9]+)([hms])(.*)$ ]]; do
        case "${BASH_REMATCH[2]}" in
            h) total=$(( total + 10#${BASH_REMATCH[1]} * 3600 )) ;;
            m) total=$(( total + 10#${BASH_REMATCH[1]} * 60 )) ;;
            s) total=$(( total + 10#${BASH_REMATCH[1]} )) ;;
        esac
        rest="${BASH_REMATCH[3]}"
    done
    echo "$total"
}

# A kubectl error while polling (see retry) only means not yet.
wait_for_application() {
    local name="$1" timeout="$2" status="" logged="" out deadline
    deadline=$(( $(date +%s) + $(duration_seconds "$timeout") ))

    log "Waiting for Application $name to be Synced and Healthy"
    while :; do
        if out="$(kubectl -n argocd get application "$name" -o jsonpath='{.status.sync.status}/{.status.health.status}' 2>/dev/null)"; then
            [ "$out" = "/" ] && status="" || status="$out"
        fi
        [ "$status" = "Synced/Healthy" ] && break
        if [ "$status" != "$logged" ]; then
            log "Application $name: ${status:-<no status yet>}"
            logged="$status"
        fi
        if [ "$(date +%s)" -ge "$deadline" ]; then
            {
                echo "Application $name last status: ${status:-<none>}"
                echo "Conditions: $(kubectl -n argocd get application "$name" -o jsonpath='{.status.conditions}' 2>&1 || true)"
                echo "Last operation: $(kubectl -n argocd get application "$name" -o jsonpath='{.status.operationState.message}' 2>&1 || true)"
            } >&2
            fail "Application $name was not Synced and Healthy within $timeout (last status: ${status:-<none>})."
        fi
        sleep 10
    done
    log "Application $name is Synced and Healthy"
}

# Sets CLONED_DIR; under --clone-dir the clone is kept.
clone_chart_branch() {
    local repo="$1" branch="$2"

    if [ -n "$CLONE_PARENT" ]; then
        mkdir -p "$CLONE_PARENT"
        CLONED_DIR="$(mktemp -d "$CLONE_PARENT/percona-helm-charts.XXXXXX")"
    else
        CLONED_DIR="$(mktemp -d)"
    fi
    log "Cloning $repo branch $branch into $CLONED_DIR"
    git clone --branch "$branch" --depth 1 "$repo" "$CLONED_DIR" \
        || fail "could not clone $repo branch '$branch'."
}

if [ "$CHART_BRANCH" != "latest" ]; then
    clone_chart_branch "$CHART_REPO" "$CHART_BRANCH"
    CLONE_DIR="$CLONED_DIR"

    [ -d "$CLONE_DIR/charts/pmm-ha" ] \
        || fail "branch '$CHART_BRANCH' of $CHART_REPO has no charts/pmm-ha."
    CHART_DIR="$CLONE_DIR"
fi

# Where the dependencies chart is read from; empty for the published chart in helm mode.
DEPS_CHART_PATH=""
if [ "$INSTALL_METHOD" = "argocd" ] && [ "$DEPS_CHART_SOURCE" = "released" ]; then
    if [ -n "$CLONE_PARENT" ]; then
        mkdir -p "$CLONE_PARENT"
        DEPS_CLONE_DIR="$(mktemp -d "$CLONE_PARENT/percona-helm-charts.XXXXXX")"
    else
        DEPS_CLONE_DIR="$(mktemp -d)"
    fi
    log "Pulling pmm-ha-dependencies $DEPS_CHART_RESOLVED_VERSION into $DEPS_CLONE_DIR"
    helm pull percona/pmm-ha-dependencies --version "$DEPS_CHART_RESOLVED_VERSION" --untar --untardir "$DEPS_CLONE_DIR" \
        || fail "could not pull pmm-ha-dependencies $DEPS_CHART_RESOLVED_VERSION from $CHART_HELM_REPO."
    DEPS_CHART_PATH="$DEPS_CLONE_DIR/pmm-ha-dependencies"
elif [ "$DEPS_SEPARATE" = "true" ] && { [ "$INSTALL_DEPS" = "true" ] || [ "$INSTALL_METHOD" = "argocd" ]; }; then
    clone_chart_branch "$DEPS_CHART_REPO" "$DEPS_CHART_BRANCH"
    DEPS_CLONE_DIR="$CLONED_DIR"
    DEPS_CHART_PATH="$DEPS_CLONE_DIR/charts/pmm-ha-dependencies"
    [ -d "$DEPS_CHART_PATH" ] \
        || fail "branch '$DEPS_CHART_BRANCH' of $DEPS_CHART_REPO has no charts/pmm-ha-dependencies."
elif [ -n "$CHART_DIR" ]; then
    DEPS_CHART_PATH="$CHART_DIR/charts/pmm-ha-dependencies"
fi

if [ "$INSTALL_PMM" = "true" ] && [ -z "$IMAGE" ]; then
    IMAGE="$(latest_released_image)"
    log "No --image given, installing the latest released image: $IMAGE"
fi

DIAGNOSTICS_ENABLED="true"

if [ "$INSTALL_METHOD" = "argocd" ] && [ "$PMM_CHART_SOURCE" = "released" ]; then
    CHART_SOURCE="released"
    [ "$DEPS_CHART_SOURCE" = "released" ] || CHART_SOURCE="$CHART_SOURCE, dependencies from branch:$DEPS_CHART_BRANCH"
elif [ -n "${CLONE_DIR:-}" ]; then
    CHART_SOURCE="branch:$CHART_BRANCH"
    if [ "$INSTALL_METHOD" = "argocd" ] && [ "$DEPS_CHART_SOURCE" = "released" ]; then
        CHART_SOURCE="$CHART_SOURCE, dependencies released $DEPS_CHART_RESOLVED_VERSION"
    elif [ -n "${DEPS_CLONE_DIR:-}" ]; then
        CHART_SOURCE="$CHART_SOURCE, dependencies from branch:$DEPS_CHART_BRANCH"
    fi
elif [ -n "$CHART_DIR" ]; then
    CHART_SOURCE="dir:$CHART_DIR"
else
    CHART_SOURCE="published"
fi

log "Platform $PLATFORM, namespace $NAMESPACE, charts $CHARTS, chart source $CHART_SOURCE"
kubectl create namespace "$NAMESPACE" --dry-run=client -o yaml | kubectl apply -f -

DEPS_CHART="percona/pmm-ha-dependencies"
PMM_CHART="percona/pmm-ha"
# Separate: the two charts are released on their own lineages, so one version
# cannot pin both.
DEPS_CHART_ARGS=()
PMM_CHART_ARGS=()
[ -n "$DEPS_CHART_VERSION" ] && DEPS_CHART_ARGS+=(--version "$DEPS_CHART_VERSION")
[ -n "$CHART_VERSION" ] && PMM_CHART_ARGS+=(--version "$CHART_VERSION")

if [ -n "$CHART_DIR" ]; then
    DEPS_CHART="$DEPS_CHART_PATH"
    PMM_CHART="$CHART_DIR/charts/pmm-ha"
    DEPS_CHART_ARGS=()   # a checkout carries its own version
    PMM_CHART_ARGS=()
    { [ -n "$CHART_VERSION" ] || [ -n "$DEPS_CHART_VERSION" ]; } && log "WARNING: chart versions ignored, $CHART_SOURCE carries its own"

    helm repo add percona https://percona.github.io/percona-helm-charts/ --force-update
    helm repo add haproxytech https://haproxytech.github.io/helm-charts/ --force-update
    helm repo add prometheus-community https://prometheus-community.github.io/helm-charts --force-update
    helm repo add vm https://victoriametrics.github.io/helm-charts/ --force-update
    helm repo add altinity https://helm.altinity.com --force-update
    helm repo update

    [ "$INSTALL_DEPS" = "true" ] && helm dependency update "$DEPS_CHART"
    [ "$INSTALL_PMM" = "true" ] && helm dependency update "$PMM_CHART"
else
    helm repo add percona https://percona.github.io/percona-helm-charts/ --force-update
    helm repo update

    if [ "$INSTALL_PMM" = "true" ] && [ -z "$CHART_VERSION" ] && [ "$INSTALL_METHOD" != "argocd" ]; then
        log "WARNING: no --chart-version, installing the latest published $PMM_CHART"
        helm search repo "$PMM_CHART" || true
    fi
fi

# The chart hard-codes HAProxy's resolver as kube-dns.kube-system and exposes no
# value for it, so OpenShift needs the template itself rewritten - which only
# works from a chart on disk.
if [ "$PLATFORM" = "openshift" ] && [ "$INSTALL_PMM" = "true" ]; then
    PATCH_DIR="$(mktemp -d)"

    if [ -z "$CHART_DIR" ]; then
        log "Pulling $PMM_CHART into $PATCH_DIR to patch its HAProxy resolver"
        helm pull "$PMM_CHART" --untar --untardir "$PATCH_DIR" ${PMM_CHART_ARGS[@]+"${PMM_CHART_ARGS[@]}"}
        PMM_CHART_ARGS=()
    else
        # Patch a copy: --chart-dir may well be someone's working checkout.
        log "Copying $PMM_CHART into $PATCH_DIR to patch its HAProxy resolver"
        cp -R "$PMM_CHART" "$PATCH_DIR/pmm-ha"
    fi

    PMM_CHART="$PATCH_DIR/pmm-ha"

    HAPROXY_CONFIGMAP="$PMM_CHART/templates/haproxy-configmap.yaml"
    [ -f "$HAPROXY_CONFIGMAP" ] || fail "cannot find $HAPROXY_CONFIGMAP to patch the HAProxy resolver."
    sed -i.bak 's/kube-dns.kube-system.svc.cluster.local/dns-default.openshift-dns.svc.cluster.local/g' "$HAPROXY_CONFIGMAP"
    rm -f "${HAPROXY_CONFIGMAP}.bak"
    grep -q 'dns-default.openshift-dns' "$HAPROXY_CONFIGMAP" || fail "the HAProxy resolver patch did not apply; the chart may have changed."
fi

# Charts that ship examples/values-openshift.yaml (pmm-ha since PMM-15426, the
# dependencies since PMM-14746) pin uids restricted-v2 refuses unless it is applied.
OPENSHIFT_DEPS_VALUES=()
OPENSHIFT_PMM_VALUES=()
if [ "$PLATFORM" = "openshift" ]; then
    if [ "$INSTALL_DEPS" = "true" ]; then
        if [ -z "$CHART_DIR" ]; then
            DEPS_PULL_DIR="${PATCH_DIR:-$(mktemp -d)}"
            PATCH_DIR="$DEPS_PULL_DIR"
            helm pull "$DEPS_CHART" --untar --untardir "$DEPS_PULL_DIR" ${DEPS_CHART_ARGS[@]+"${DEPS_CHART_ARGS[@]}"}
            DEPS_CHART="$DEPS_PULL_DIR/pmm-ha-dependencies"
            DEPS_CHART_ARGS=()
        fi
        [ -f "$DEPS_CHART/examples/values-openshift.yaml" ] && OPENSHIFT_DEPS_VALUES=(-f "$DEPS_CHART/examples/values-openshift.yaml")
    fi
    if [ "$INSTALL_PMM" = "true" ] && [ -f "$PMM_CHART/examples/values-openshift.yaml" ]; then
        OPENSHIFT_PMM_VALUES=(-f "$PMM_CHART/examples/values-openshift.yaml")
    fi
    log "OpenShift overlays: deps '${OPENSHIFT_DEPS_VALUES[*]:-none}', pmm-ha '${OPENSHIFT_PMM_VALUES[*]:-none}'"
fi

# The grants below serve the pmm-ha chart's pods only - the dependencies chart never
# needed them - and are skipped next to its overlay, which anyuid would override.
if [ "$PLATFORM" = "openshift" ] && [ "$INSTALL_PMM" = "true" ] && [ "${#OPENSHIFT_PMM_VALUES[@]}" -eq 0 ]; then
    # What `oc adm policy add-scc-to-group` does, in plain RBAC - no oc binary
    # needed. ClusterRoleBindings, not RoleBindings: an SCC is a cluster-scoped
    # resource, so a namespaced binding grants nothing.
    #
    # anyuid covers the PMM Server pods; kube-state-metrics additionally asks for
    # seccomp RuntimeDefault, which anyuid does not allow, and a fixed UID, which
    # restricted-v2 does not allow - nonroot-v2 is the one SCC that permits both.
    for scc in anyuid nonroot-v2; do
        log "Granting $scc to service accounts in $NAMESPACE"
        kubectl create clusterrolebinding "pmm-ha-${scc}-${NAMESPACE}" \
            --clusterrole="system:openshift:scc:${scc}" \
            --group="system:serviceaccounts:${NAMESPACE}" \
            --dry-run=client -o yaml | kubectl apply -f -
    done
fi

if [ "$INSTALL_METHOD" = "argocd" ]; then
    install_argocd
    create_gitops_secrets
fi

if [ "$INSTALL_DEPS" = "true" ]; then
    if [ "$INSTALL_METHOD" = "argocd" ]; then
        log "Applying the $DEPS_RELEASE Application, $(argocd_source_label "$DEPS_CHART_SOURCE" "$DEPS_CHART_RESOLVED_VERSION" "$DEPS_CHART_BRANCH_SPEC")"
        render_argocd_manifests deps | kubectl apply -f -
        wait_for_application "$DEPS_RELEASE" "$TIMEOUT"
    else
        log "Installing $DEPS_CHART as $DEPS_RELEASE"
        helm upgrade --install "$DEPS_RELEASE" "$DEPS_CHART" \
            --namespace "$NAMESPACE" \
            --wait --timeout "$TIMEOUT" \
            ${OPENSHIFT_DEPS_VALUES[@]+"${OPENSHIFT_DEPS_VALUES[@]}"} \
            ${DEPS_CHART_ARGS[@]+"${DEPS_CHART_ARGS[@]}"}
    fi

    for operator in "${OPERATOR_NAMES[@]}"; do
        log "Waiting for operator $operator"
        wait_for_pods_ready "app.kubernetes.io/name=$operator" "$operator"
    done

    if [ "$WEBHOOK_SETTLE_SECONDS" -gt 0 ] && [ "$INSTALL_PMM" = "true" ]; then
        log "Letting operator webhooks settle for ${WEBHOOK_SETTLE_SECONDS}s"
        sleep "$WEBHOOK_SETTLE_SECONDS"
    fi
else
    log "Leaving $DEPS_RELEASE alone, --charts $CHARTS"
fi

if [ "$INSTALL_PMM" = "false" ]; then
    write_summary

    kubectl get pods -n "$NAMESPACE" -o wide

    cat <<DEPS_SUMMARY_EOF

=================== PMM HA DEPENDENCIES READY ==============
 Platform   : $PLATFORM
 Namespace  : $NAMESPACE
 Release    : $DEPS_RELEASE ($(release_chart "$DEPS_RELEASE"))
 Summary    : $SUMMARY_FILE
============================================================
DEPS_SUMMARY_EOF

    exit 0
fi

# A restore brings the source's grafana database, admin password included, while
# the operators create their users from pmm-secret at install time - so a restore
# target starts on the source's secret rather than being handed it afterwards.
if [ -n "$PMM_SECRET_FROM" ]; then
    copy_source_secret pmm-secret || fail "no pmm-secret in namespace $PMM_SECRET_FROM to copy."
fi

if [ "$INSTALL_METHOD" = "argocd" ]; then
    log "Applying the pmm-ha AppProject and the $RELEASE Application, $(argocd_source_label "$PMM_CHART_SOURCE" "$PMM_CHART_RESOLVED_VERSION" "$CHART_BRANCH_SPEC"), image $IMAGE"
    render_argocd_manifests pmm | kubectl apply -f -
    wait_for_application "$RELEASE" "$TIMEOUT"
else
    ensure_pmm_secret

    if [ "$BACKUP_ENABLED" = "true" ]; then
        ensure_backup_secret
        [ "$BACKUP_MINIO" = "false" ] || deploy_minio
    fi

    log "Installing $PMM_CHART as $RELEASE on image $IMAGE"
    helm upgrade --install "$RELEASE" "$PMM_CHART" \
        --namespace "$NAMESPACE" \
        ${OPENSHIFT_PMM_VALUES[@]+"${OPENSHIFT_PMM_VALUES[@]}"} \
        --set secret.create=false \
        --set secret.name=pmm-secret \
        --wait --timeout "$TIMEOUT" \
        --set "image.repository=${IMAGE%:*}" \
        --set "image.tag=${IMAGE##*:}" \
        --set-string pmmEnv.PMM_DEV_TELEMETRY_DISABLE_SEND=1 \
        ${PMM_CHART_ARGS[@]+"${PMM_CHART_ARGS[@]}"} ${PLATFORM_SET[@]+"${PLATFORM_SET[@]}"} \
        ${HAPROXY_SET[@]+"${HAPROXY_SET[@]}"} \
        ${BACKUP_SET[@]+"${BACKUP_SET[@]}"} ${EXTRA_SET[@]+"${EXTRA_SET[@]}"}
fi

# A chart from before PMM-13858 ignores centralBackupStorage without a word.
if [ "$BACKUP_ENABLED" = "true" ] && ! kubectl get deployment "${RELEASE}-backup-tools" -n "$NAMESPACE" >/dev/null 2>&1; then
    fail "backups were requested, but $CHART_SOURCE rendered no ${RELEASE}-backup-tools Deployment; it predates backup support."
fi

# Resolved by label rather than named: the StatefulSet is named after the release.
log "Waiting for the PMM Server StatefulSet to roll out"
STATEFULSET=""
STS_DEADLINE=$(( $(date +%s) + 300 ))
until STATEFULSET="$(kubectl get statefulset -n "$NAMESPACE" -l "$PMM_SERVER_SELECTOR" -o name | head -1)"; [ -n "$STATEFULSET" ]; do
    [ "$(date +%s)" -lt "$STS_DEADLINE" ] || fail "no StatefulSet matching '$PMM_SERVER_SELECTOR' appeared within 5m."
    sleep 10
done
retry kubectl rollout status "$STATEFULSET" -n "$NAMESPACE" --timeout="$TIMEOUT"

# HAProxy's readiness gates on those backends, so it is waited on second: a stuck
# server then surfaces as the rollout above, not as an opaque HAProxy timeout.
log "Waiting for HAProxy"
wait_for_pods_ready "$HAPROXY_SELECTOR" "HAProxy"

log "Waiting for the operators to finish rolling their StatefulSets"
wait_for_statefulsets_rolled

PMM_URL=""
EXTERNAL_HOST=""
if [ "$EXTERNAL_ACCESS" = "true" ]; then
    case "$PLATFORM" in
        eks)
            INGRESS_PATH='{.status.loadBalancer.ingress[0].hostname}'
            ;;
        lke)
            INGRESS_PATH='{.status.loadBalancer.ingress[0].ip}'
            ;;
        openshift)
            kubectl apply -f - <<ROUTE_EOF
apiVersion: route.openshift.io/v1
kind: Route
metadata:
  name: pmm-ha-route
  namespace: ${NAMESPACE}
  labels:
    app: pmm-ha
spec:
  to:
    kind: Service
    name: ${HAPROXY_SERVICE}
    weight: 100
  port:
    targetPort: https
  tls:
    termination: passthrough
    insecureEdgeTerminationPolicy: Redirect
  wildcardPolicy: None
ROUTE_EOF
            INGRESS_PATH=''
            ;;
    esac

    log "Waiting for the external address"
    HOST_DEADLINE=$(( $(date +%s) + 600 ))
    until [ -n "$EXTERNAL_HOST" ]; do
        if [ "$PLATFORM" = "openshift" ]; then
            EXTERNAL_HOST="$(kubectl get route pmm-ha-route -n "$NAMESPACE" -o jsonpath='{.spec.host}' 2>/dev/null || true)"
        else
            EXTERNAL_HOST="$(kubectl get svc "$HAPROXY_SERVICE" -n "$NAMESPACE" -o jsonpath="$INGRESS_PATH" 2>/dev/null || true)"
        fi
        [ -n "$EXTERNAL_HOST" ] && break
        [ "$(date +%s)" -lt "$HOST_DEADLINE" ] || fail "no external address was assigned within 10m."
        sleep 15
    done

    # Linode's per-IP rDNS name, for anything that refuses raw-IP HTTPS.
    if [ "$PLATFORM" = "lke" ]; then
        LINODE_HOST="$(echo "$EXTERNAL_HOST" | tr '.' '-').ip.linodeusercontent.com"
        log "Linode rDNS hostname: $LINODE_HOST"
    fi

    PMM_URL="https://${EXTERNAL_HOST}"

    # Pods Ready does not mean the front end serves; an exact 200 does. `curl -f`
    # would accept a redirect, so the code is compared instead.
    log "Waiting for PMM to answer 200 on ${PMM_URL}/v1/readyz"
    READYZ_DEADLINE=$(( $(date +%s) + 600 ))
    until [ "$(curl -k -sS -m 10 -o /dev/null -w '%{http_code}' "${PMM_URL}/v1/readyz" 2>/dev/null)" = "200" ]; do
        [ "$(date +%s)" -lt "$READYZ_DEADLINE" ] || fail "PMM did not answer 200 on ${PMM_URL}/v1/readyz within 10m."
        sleep 10
    done
    log "PMM is serving on $PMM_URL"
fi

if [ "$INSTALL_METHOD" = "argocd" ] && [ "$PMM_CHART_SOURCE" = "released" ]; then
    RELEASE_CHART="pmm-ha-$PMM_CHART_RESOLVED_VERSION"
elif [ "$INSTALL_METHOD" = "argocd" ]; then
    RELEASE_CHART="$(chart_yaml_version "$CHART_DIR/charts/pmm-ha")"
else
    RELEASE_CHART="$(release_chart "$RELEASE")"
fi
write_summary

kubectl get pods -n "$NAMESPACE" -o wide

cat <<SUMMARY_EOF

======================= PMM HA READY =======================
 Platform   : $PLATFORM
 Namespace  : $NAMESPACE
 Release    : $RELEASE ($RELEASE_CHART)
 Image      : $IMAGE
 URL        : ${PMM_URL:-<no external access; pass --external-access>}
 Backups    : $([ "$BACKUP_ENABLED" = "true" ] && echo "s3://$BACKUP_S3_BUCKET/$NAMESPACE/$RELEASE ${BACKUP_S3_ENDPOINT:+via $BACKUP_S3_ENDPOINT}" || echo "off")
 Summary    : $SUMMARY_FILE (credentials, mode 600)
============================================================
SUMMARY_EOF
