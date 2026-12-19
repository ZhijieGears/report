#!/usr/bin/env bash
# Regenerates tests/sources/typst/grouped.json: Typst lays out grouped.typ (written by tests/make) with the Gear's
# fonts (bench/fonts.sh), and pdftotext reads the words back. TYPST is the typst 0.15.1 binary of its release
# (https://github.com/typst/typst/releases/tag/v0.15.1, typst-x86_64-unknown-linux-musl.tar.xz, sha256
# a6d077d0a95eed5a2eba715b2dae06be954f624ccbf85758a03f389ded33118c).
set -euo pipefail
cd "$(dirname "$0")"
fonts=$(../../../bench/fonts.sh)
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
"$TYPST" compile --ignore-system-fonts --font-path "$fonts" grouped.typ "$out/grouped.pdf"
pdftotext -bbox "$out/grouped.pdf" - | python3 -I words.py "$("$TYPST" --version) release binary x86_64-unknown-linux-musl" "$(pdftotext -v 2>&1 | head -1)" > grouped.json
