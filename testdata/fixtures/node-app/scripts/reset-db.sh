#!/usr/bin/env bash
set -euo pipefail
dropdb --if-exists acme
createdb acme
timeout 30 pg_isready -h localhost
