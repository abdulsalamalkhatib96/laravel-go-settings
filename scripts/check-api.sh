#!/usr/bin/env bash
# Compare both modules from separate checkouts, including all exported subpackages.
set -euo pipefail
export GOWORK=off GOFLAGS=-buildvcs=false
base=$(cd "${1:?pass the baseline checkout directory}" && pwd)
current=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for dir in . laravel; do
    module=$(cd "$base/$dir" && go list -m)
    test "$(cd "$current/$dir" && go list -m)" = "$module"
    echo "Checking $module"
    (cd "$base/$dir" && go list -mod=readonly -deps ./... >/dev/null && apidiff -m -w "$tmp/before" "$module")
    (cd "$current/$dir" && go list -mod=readonly -deps ./... >/dev/null && apidiff -m -w "$tmp/after" "$module")
    apidiff -m -incompatible "$tmp/before" "$tmp/after" >"$tmp/breaks"
    if test -s "$tmp/breaks"; then
        cat "$tmp/breaks"
        exit 1
    fi
    apidiff -m "$tmp/before" "$tmp/after"
done
