#!/bin/sh
# Makes a folder from which the tools install a remote. It needs only this
# directory, and one file of Logitech.
#
#   ./run harmony prepare DIR [FIRMWARE.hfw2]
#
# DIR must not exist. The firmware comes from the server of Logitech. If that
# server does not have it, it comes from a private copy, with gh. Or give the
# file yourself. In each case, the checksum must be right.
set -eu
[ $# = 1 ] || [ $# = 2 ] || { sed -n '2,9p' "$0"; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
dir=$1
given=${2:-}
# The same file is for the skins 99, 100, 102, 105, 108, 111 and 112.
url=${TALLY_FIRMWARE_URL:-https://d3pk1wwd3l8fri.cloudfront.net/sus/images/102/4.15.330.8596752.hfw2}
copy=${TALLY_FIRMWARE_COPY:-danielbodart/tally-archive}
name=remote_102_4.15.330.hfw2
good() { (cd "$dir/firmware" && sha256sum --status -c "$here/logitech.sha256" 2>/dev/null); }

[ ! -e "$dir" ] || { echo "Error: $dir exists" >&2; exit 1; }
mkdir -p "$dir/firmware"
if [ -n "$given" ]; then
  cp "$given" "$dir/firmware/$name"
  good || { echo "Error: $given is not the firmware 4.15.330" >&2; rm -rf "$dir"; exit 1; }
elif curl -fsSL --connect-timeout 15 --max-time 300 -o "$dir/firmware/$name" "$url" && good; then
  echo "firmware: from Logitech"
elif gh api "repos/$copy/contents/$name" -H "Accept: application/vnd.github.raw" > "$dir/firmware/$name" && good; then
  echo "firmware: from $copy"
else
  echo "Error: no firmware from Logitech or from $copy. Give the file: prepare DIR FILE" >&2
  rm -rf "$dir"
  exit 1
fi
cp -r "$here/tools" "$here/remote" "$here/docs" "$dir/"
tar xzf "$here/harmony-remote-base-v4.1.3.tar.gz" -C "$dir"
cp "$here/remote/b64dec_tiny" "$dir/bin/"
for n in dropbear dropbearkey scp; do cp "$dir/bin/dropbearmulti_musl" "$dir/bin/$n"; done
# The tools look for these at the top, as in the release of Harmony-NG.
for n in init.sh factory_reset.sh rcS.local remote_watchdog.sh safe_reboot.sh; do cp "$dir/remote/$n" "$dir/"; done
echo "ready: $dir. Next: the stages in docs/harmony-remote.md"
