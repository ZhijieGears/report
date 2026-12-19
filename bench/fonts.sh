#!/usr/bin/env bash
# Prints a directory with the fonts of the Gear's font tars unpacked, from gearkit's cache of the files gear.yaml
# lists (<user cache>/gears/data/<sha256>), for the native candidates and the reference to shape with the same fonts.
set -euo pipefail
root=$(git rev-parse --show-toplevel)
dir="${XDG_CACHE_HOME:-$HOME/.cache}/gears/fonts/report"
mkdir -p "$dir"
for name in liberation noto-sans-sc noto-sans-arabic noto-sans-hebrew noto-sans-thai noto-sans-devanagari noto-sans-lao noto-sans-khmer noto-sans-myanmar; do
  sha=$(awk -v n="$name" '$0 ~ "- name: "n"$" {f=1} f && /sha256:/ {print $2; exit}' "$root/gear.yaml")
  tar -xf "${XDG_CACHE_HOME:-$HOME/.cache}/gears/data/$sha" -C "$dir"
done
echo "$dir"
