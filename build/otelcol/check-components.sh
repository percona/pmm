#!/bin/bash

# Compares the components built into a collector binary with expected-components.txt.
# Usage: check-components.sh <binary>

set -o errexit
set -o nounset
set -o pipefail

expected="$(dirname "$0")/expected-components.txt"

"$1" components | awk '
    /^[a-z]+:/ { kind = $1; sub(":", "", kind); next }
    /^    - (name|scheme|module): / { print kind ": " $3 }
' | LC_ALL=C sort | diff -u "${expected}" -
