#!/bin/sh
# Builds the firmware of the dongle from this directory. tally wrote this file.
#
#   ./rebuild.sh ARCHIVE OUT
#
# ARCHIVE has the files of ../harmony-ng/archive.sha256. The PATH needs make,
# python3 and arm-none-eabi-gcc 13.3. With Nix:
#   nix shell nixpkgs#gcc-arm-embedded-13 nixpkgs#gnumake -c ./rebuild.sh ARCHIVE OUT
set -eu
[ $# = 2 ] || { sed -n '2,8p' "$0"; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
mkdir -p "$2"
out=$(cd "$2" && pwd)
w=$(mktemp -d)
trap 'rm -rf "$w"' EXIT
cp -r "$here/src" "$here/Makefile" "$w/"
unpack() { mkdir -p "$w/$2" && tar xzf "$1" -C "$w/$2" --strip-components=1; }
unpack "$1/tinyusb-90a3b7ce.tar.gz" tinyusb
unpack "$1/nrfx-11f57e57.tar.gz" tinyusb/hw/mcu/nordic/nrfx
unpack "$1/CMSIS_5-2b7495b8.tar.gz" tinyusb/lib/CMSIS_5
make -C "$w" BOARD=nrf52840dongle PROJECT=harmony-ng-rf-dongle FW_VERSION=v0.2.1 -j4
cp "$w/_build/nrf52840dongle/harmony-ng-rf-dongle.hex" "$out/"
