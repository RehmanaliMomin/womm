#!/usr/bin/env bash
# Regenerates THIRD_PARTY_NOTICES from the modules linked into the womm binary.
# Usage: scripts/notices.sh > THIRD_PARTY_NOTICES
set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
CGO_ENABLED=0 go build -o "$tmp/womm" ./cmd/womm
modcache=$(go env GOMODCACHE)
echo "womm includes the following third-party Go modules. Their licenses follow."
echo
go version -m "$tmp/womm" | awk '$1 == "dep" { print $2, $3 }' | while read -r mod ver; do
  # module cache escapes upper-case letters as !lower
  esc=$(echo "$mod" | sed -E 's/([A-Z])/!\1/g' | tr '[:upper:]' '[:lower:]')
  dir="$modcache/$esc@$ver"
  echo "================================================================================"
  echo "$mod $ver"
  echo "================================================================================"
  found=0
  for f in "$dir"/LICENSE* "$dir"/LICENCE* "$dir"/COPYING* "$dir"/NOTICE*; do
    if [ -f "$f" ]; then
      cat "$f"
      echo
      found=1
    fi
  done
  if [ "$found" = 0 ]; then
    echo "(license file not found in module cache; see https://pkg.go.dev/$mod?tab=licenses)"
  fi
  echo
done
