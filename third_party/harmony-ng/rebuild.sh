#!/bin/sh
# Builds the kernel, the modules and the root file system of the Harmony remote
# from this directory, in a container with Ubuntu 26.04.
#
#   ./rebuild.sh ARCHIVE OUT
#
# ARCHIVE has the files of archive.sha256. OUT gets harmony-remote.uImage and
# harmony-remote-rootfs.sqfs. tally wrote this file; the rest is Harmony-NG.
# The container needs the internet only for the packages of Ubuntu.
set -eu
[ $# = 2 ] || { sed -n '2,10p' "$0"; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
archive=$(cd "$1" && pwd)
mkdir -p "$2"
out=$(cd "$2" && pwd)
# The time of the last change of these sources in Harmony-NG. With it and with
# GCC 15.2.0 of Ubuntu 26.04, the result is the same file as in the release.
exec nice docker run --rm --cpus "${CPUS:-8}" -e SOURCE_DATE_EPOCH=1798515496 \
	-v "$here:/src:ro" -v "$archive:/archive:ro" -v "$out:/out" \
	"${IMAGE:-ubuntu@sha256:a8417def3fc37c2d8cf513fe69ef871d415a45a27847779fae461c5047710edd}" bash -euc '
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install -y -qq gcc make patch perl python3 libc6-dev file bzip2 kmod gcc-arm-linux-gnueabi flex bison bc xz-utils u-boot-tools squashfs-tools >/dev/null
cp -r /src /w
mkdir -p /w/build/toolchains /w/build/vendor /w/build/tmp/dropbear ~/kbuild6
tar xJf /archive/armv5-eabi--uclibc--stable-2026.08-1.tar.xz -C /w/build/toolchains
cp /archive/busybox-1.36.1.tar.bz2 /w/build/vendor/
cp /archive/dropbear-2026.94.tar.bz2 /w/build/tmp/dropbear/
cp /archive/linux-6.18.65.tar.xz ~/kbuild6/
cd /w
LINK=shared bash build/build_busybox.sh arm
bash build/build_minimal_dropbear.sh arm
bash build/build_kernel6_remote.sh
bash build/build_rootfs6_remote.sh
cp build/output/kernel6_remote/harmony-remote.uImage build/output/kernel6_remote/harmony-remote-rootfs.sqfs /out/
'
