#!/usr/bin/env bash
# Regenerates tests/sources/harfbuzz/bundled.json with uharfbuzz 0.57.0 over the Gear's fonts (bench/fonts.sh).
set -euo pipefail
cd "$(dirname "$0")"
fonts=$(../../../bench/fonts.sh)
uv run --no-project --with uharfbuzz==0.57.0 python -I bundled.py "$fonts" texts.json > bundled.json
