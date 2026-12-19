#!/usr/bin/env bash
# Measures Typst 0.15.1 laying out the grouped report of gen.py at growing row counts: wall time and peak resident
# memory (GNU time), and the pages of the PDF (pdfinfo). TYPST is the release binary tests/sources/typst/render.sh
# names; the fonts are the Gear's (../fonts.sh). Prints one line per size: rows, pages, seconds, peak KiB.
set -euo pipefail
cd "$(dirname "$0")"
fonts=$(../fonts.sh)
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
for n in "${@:-2000 10000 25000 50000}"; do
  python3 -I gen.py "$n" > "$out/r.typ"
  /usr/bin/time -f '%e %M' -o "$out/time" "$TYPST" compile --ignore-system-fonts --font-path "$fonts" "$out/r.typ" "$out/r.pdf"
  read -r secs kib < "$out/time"
  pages=$(pdfinfo "$out/r.pdf" | awk '/^Pages:/ {print $2}')
  echo "$n rows, $pages pages, $secs s, $kib KiB peak"
done
