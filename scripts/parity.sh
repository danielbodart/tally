#!/bin/sh
# Gate G5 of the Go port (PORTING.md): `tally render` of the TS and of Go
# on the same configs, with and without --faces. The file names must be
# the same, the "wrote N files" line must be the same, and each Go PNG
# must pass the pixel rule against the TS PNG of the same name.
#
# usage: scripts/parity.sh [DIR] [-strict]
#
# DIR (default dist/parity) gets the two runs, for a look by eye. Run it
# through ./run parity, which installs the TS dependencies first. Delete
# this script at the cutover, with the TS.
set -eu
unset CDPATH

cd "$(dirname "$0")/.."
out=${1:-dist/parity}
strict=${2:-}

rm -rf "$out"
mkdir -p "$out"
go build -o "$out/tally" .

status=0
for config in examples/dan-desktop.json testdata/golden/configs/dan-live.json; do
  for faces in "" --faces; do
    name=$(basename "$config" .json)${faces:+-faces}
    # The line names the directory, which differs: compare the rest.
    ts=$(bun src/main.ts render --config "$config" --out "$out/ts/$name" $faces | sed "s| to .*||")
    go=$("$out/tally" render --config "$config" --out "$out/go/$name" $faces | sed "s| to .*||")
    if [ "$ts" != "$go" ]; then
      echo "FAIL $name: the TS says '$ts', Go says '$go'"
      status=1
    fi
    go run ./internal/golden/pixeldiff $strict "$out/ts/$name" "$out/go/$name" || status=1
  done
done
if [ $status -eq 0 ]; then
  echo "parity: ok"
else
  echo "parity: FAILED"
fi
exit $status
