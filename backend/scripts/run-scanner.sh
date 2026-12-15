#!/bin/sh
# Runs the end-of-day buy scan with the project's .env loaded. Used by the
# launchd job (see scripts/com.market-platform.scanner.plist.example), and
# fine to run by hand:  backend/scripts/run-scanner.sh
set -eu
cd "$(dirname "$0")/.."
set -a
. ../.env
set +a
exec go run ./cmd/scanner
