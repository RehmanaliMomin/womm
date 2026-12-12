#!/usr/bin/env bash
# Prepares a throwaway sample project for the VHS demo (demo/womm.tape).
# Usage: demo/setup.sh   (from the repository root)
set -euo pipefail
root=/tmp/womm-demo
rm -rf "$root"
mkdir -p "$root/bin"
go build -o "$root/bin/womm" ./cmd/womm
cp -R testdata/fixtures/node-app "$root/acme-web"
