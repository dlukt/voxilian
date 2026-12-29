#!/usr/bin/env bash
# Run from the repository root with Godot 4.8 on PATH.
set -euo pipefail

log=$(mktemp)
trap 'rm -- "$log"' EXIT
run_client_check() {
  timeout 90s godot --headless --path . "$@" 2>&1 | tee "$log"
  # Godot can report script or resource errors and still exit successfully.
  if grep -Eq '^[[:space:]]*(SCRIPT ERROR|SHADER ERROR|ERROR|Parse Error):' "$log"; then
    exit 1
  fi
}

godot --version | grep -E '^4\.8\.'
run_client_check --import
run_client_check --script res://testdata/world/contract.gd
grep -q '^world manifest, portal, chunk and 88 generated terrain vectors passed' "$log"
run_client_check --fixed-fps 60 --script res://tests/run.gd
grep -Eq '^Client tests: [1-9][0-9]* passed, 0 failed' "$log"
run_client_check --fixed-fps 60 --quit-after 300
