#!/bin/sh
# Makes harmony-remote-base-v4.1.3.tar.gz from the release file of Harmony-NG:
# only the kernel, the root file system, BusyBox and dropbear. It leaves out the
# interface, the fonts and the themes, which have the logos of other companies.
#
#   ./make-base.sh harmony-remote-v4.1.3.tar.gz OUT.tar.gz
set -eu
[ $# = 2 ] || { sed -n '2,6p' "$0"; exit 2; }
echo "b052c8ebf78a905a5f104bb9bdd2a07e5dcebe8085727f930b6a550d87d536b8  $1" | sha256sum -c - >&2
w=$(mktemp -d)
trap 'rm -rf "$w"' EXIT
tar xzf "$1" -C "$w" ./kernel6 ./bin/busybox ./bin/busybox_stock ./bin/dropbearmulti_musl ./bin/platform ./VERSION ./LICENSE
tar -C "$w" --sort=name --owner=0 --group=0 --numeric-owner --mtime=@1798515496 --format=ustar -c . | gzip -n9 > "$2"
