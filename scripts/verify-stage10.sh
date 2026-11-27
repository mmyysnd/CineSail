#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export CINESAIL_VERIFY_STAGE=10
exec bash scripts/verify-stage6.sh "$@"
