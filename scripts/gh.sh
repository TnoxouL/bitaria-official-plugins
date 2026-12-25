#!/usr/bin/env bash
set -euo pipefail

token="$(gh auth token -u TnoxouL)"
GH_TOKEN="$token" exec gh "$@"
