#!/usr/bin/env bash
#
# PMM Server installer for Linux hosts without container support.
#
# This file is a bash script followed by a gzipped tarball: the installer program and every
# component PMM Server needs. Nothing is downloaded while it runs. It unpacks itself into a
# temporary directory, runs the installer from there, and cleans up afterwards.
#
# Usage: sudo ./pmm-server-installer.sh [install|check|uninstall] [flags]
#        ./pmm-server-installer.sh --help
#
# Extra options handled here, before the installer starts:
#   --extract-only DIR   Unpack the payload into DIR and exit, to inspect it.

set -o errexit
set -o nounset
set -o pipefail

MARKER='__PMM_PAYLOAD_BELOW__'

die() {
    echo "ERROR: $*" >&2
    exit 1
}

[ "$(uname -s)" = "Linux" ] || die "this installer supports Linux only."
for tool in tar gzip tail awk mktemp; do
    command -v "$tool" > /dev/null 2>&1 || die "'$tool' is required but was not found."
done

payload_line=$(awk -v marker="$MARKER" '$0 == marker { print NR + 1; exit }' "$0")
[ -n "$payload_line" ] || die "the payload is missing, this file is incomplete or was modified."

extract_only=""
if [ "${1:-}" = "--extract-only" ]; then
    extract_only="${2:-}"
    [ -n "$extract_only" ] || die "--extract-only needs a directory."
    mkdir -p "$extract_only"
    tail -n +"$payload_line" "$0" | tar -xzf - -C "$extract_only"
    echo "Unpacked into $extract_only"
    exit 0
fi

# Every command but check and help changes the system, and the installer needs the same rights.
needs_root=1
for arg in "$@"; do
    case "$arg" in
        check | -h | -help | --help) needs_root=0 ;;
    esac
done
if [ "$needs_root" = 1 ] && [ "$(id -u)" != 0 ]; then
    die "administrator access is required, run it with sudo: sudo $0 $*"
fi

workdir=$(mktemp -d "${TMPDIR:-/tmp}/pmm-installer.XXXXXX")
trap 'rm -rf "$workdir"' EXIT

echo "Unpacking the installer..." >&2
tail -n +"$payload_line" "$0" | tar -xzf - -C "$workdir"

# Not exec: the trap above has to remove the unpacked payload when the installer returns.
"$workdir/pmm-installer" "$@"
exit $?

__PMM_PAYLOAD_BELOW__
