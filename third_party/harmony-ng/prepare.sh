#!/bin/sh
# Makes a folder from which the tools install a remote, without Harmony-NG.
#
#   ./prepare.sh ARCHIVE DIR
#
# ARCHIVE has the files of archive.sha256. DIR must not exist. Then, in DIR:
#   python3 tools/harmony_firmware.py flash --target remote --firmware FILE.hfw2
#   python3 remote/setup_remote.py
#   python3 tools/install_remote_kernel6.py --backup
set -eu
[ $# = 2 ] || { sed -n '2,10p' "$0"; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
base=harmony-remote-base-v4.1.3.tar.gz
(cd "$1" && grep " $base\$" "$here/archive.sha256" | sha256sum -c -)
mkdir "$2"
cp -r "$here/tools" "$here/remote" "$here/docs" "$2/"
tar xzf "$1/$base" -C "$2"
cp "$here/remote/b64dec_tiny" "$2/bin/"
for n in dropbear dropbearkey scp; do cp "$2/bin/dropbearmulti_musl" "$2/bin/$n"; done
# The tools look for these at the top, as in the release of Harmony-NG.
for n in init.sh factory_reset.sh rcS.local remote_watchdog.sh safe_reboot.sh; do cp "$2/remote/$n" "$2/"; done
echo "ready: $2"
