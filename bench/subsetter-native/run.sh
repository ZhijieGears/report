#!/usr/bin/env bash
# The native measurement of subsetter (devkit README, bench/native.yaml), with the Gear's fonts (../fonts.sh) and the
# subset cases the Go candidates get (../cases/dump).
set -euo pipefail
CASES=$(mktemp)
trap 'rm -f "$CASES"' EXIT
(cd .. && go run ./cases/dump subset) > "$CASES"
FONTS=$(../fonts.sh) CASES=$CASES cargo run --release --locked --quiet
