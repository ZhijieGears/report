#!/usr/bin/env bash
# The native measurement of ICU4X's line segmenter (devkit README, bench/native.yaml).
set -euo pipefail
exec cargo run --release --locked --quiet
