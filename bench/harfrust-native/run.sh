#!/usr/bin/env bash
# The native measurement of harfrust (devkit README, bench/native.yaml), with the Gear's fonts (../fonts.sh).
set -euo pipefail
FONTS=$(../fonts.sh) exec cargo run --release --locked --quiet
