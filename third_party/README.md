# Copies from other projects

tally needs some parts of [Harmony-NG](https://github.com/Harmony-NG/harmony-ng) to install, recover and build the system of the Harmony remote.
This directory has copies of them. So tally still works if that project goes away.

Harmony-NG did the hard work: the kernel, the drivers, the install tools and the firmware of the dongle. Thank you to iranl and the contributors.

## What is here

| Directory | Source | Licence |
|---|---|---|
| `harmony-ng/tools`, `remote`, `docs`, and the scripts in `build` | harmony-ng, tag `v4.1.3`, commit `ff610c344efd008df07d234520aec7131486a643` | MIT: [`LICENSE`](harmony-ng/LICENSE) |
| `harmony-ng/build/kernel6_remote/drivers`, `patches` and `*.dts`, and `harmony-ng/build/kernel6/drivers` | The same commit | GPL-2.0: [`GPL-2.0.txt`](harmony-ng/build/GPL-2.0.txt) |
| `harmony-ng/reference/remote_rf.c` (MIT), `harmony_cc2544.c` (GPL-2.0) | harmony-ng, commit `eb834443c`, the one that [harmony-remote.md](../docs/harmony-remote.md) cites | See the left column |
| `harmony-ng/reference`, the other files | `v4.1.3`, from `payload/source/remote` | MIT |
| `harmony-ng-rf-dongle` | harmony-ng-rf-dongle, tag `v0.2.1`, commit `27ea9f96661fc49b98b69d3c6f97bc013d3a3d93` | MIT: [`LICENSE`](harmony-ng-rf-dongle/LICENSE) |

The code of tally does not link or include these files. They are separate programs beside tally. tally stays under the MIT licence.

The files are the originals, with one change:

- `harmony-ng/tools/harmony_firmware.py`: we removed the key of Logitech for its update service. So it cannot download firmware. Give it a file with `--firmware`.

tally wrote `rebuild.sh`, `make-base.sh`, `prepare.sh`, the `*.sha256` files, `verify.sh` and this text. `GPL-2.0.txt` comes from Linux 6.18.65.

## The archive

Some files are too large for git, or we cannot publish them. They are in an archive on your own computer. tally does not publish this archive.

- [`harmony-ng/archive.sha256`](harmony-ng/archive.sha256) lists the public files with their checksums.
- [`harmony-ng/private.sha256`](harmony-ng/private.sha256) lists the firmware of Logitech. Its licence does not let us share it. **Keep your own copy:** the update service of Logitech stopped in December 2026, as Harmony-NG reports.

| File | Use | Licence |
|---|---|---|
| `harmony-remote-base-v4.1.3.tar.gz` | The kernel, the root file system, BusyBox and dropbear, ready to install | GPL-2.0, LGPL-2.1, MIT |
| `linux-6.18.65.tar.xz`, `busybox-1.36.1.tar.bz2`, `uClibc-ng-1.0.59.tar.xz`, `dropbear-2026.94.tar.bz2` | The sources of that file | GPL-2.0, GPL-2.0, LGPL-2.1, MIT |
| `armv5-eabi--uclibc--stable-*` | The compilers, from Bootlin | GPL and others |
| `tinyusb-*`, `nrfx-*`, `CMSIS_5-*` | For a build of the dongle's firmware | MIT, BSD-3-Clause, Apache-2.0 |
| `harmony-ng-rf-dongle-v0.2.1*` | The firmware of the dongle, and its git history | MIT, and the three above |
| `harmony-ng-v4.1.3.bundle` | The git history of Harmony-NG | MIT and others |
| `harmony-remote-v4.1.3.tar.gz`, `stock-remote/` | The release files of Harmony-NG. The rollback to the stock kernel can need the second one | MIT and others, with logos of other companies |

## How to use it

1. Check the copies: `./run third-party`. With an archive: `./run third-party ARCHIVE`.
2. Make a folder for an install: `third_party/harmony-ng/prepare.sh ARCHIVE DIR`. Then do the [stages](../docs/harmony-remote.md#stages) in that folder.
3. Go back to the stock kernel: add `--runtime ARCHIVE/stock-remote/harmony-remote-v4.0.0.tar.gz` to `tools/rollback_remote_kernel6.py`.
4. Build the kernel and the root file system: `third_party/harmony-ng/rebuild.sh ARCHIVE OUT`. This needs Docker, and the internet for the packages of Ubuntu. On 2 January 2027 the result was the same as the release, byte for byte.
5. Build the firmware of the dongle: `third_party/harmony-ng-rf-dongle/rebuild.sh ARCHIVE OUT`. The result was the same as the release too. To make the DFU package from it, you need `nrfutil`.

If you publish `harmony-remote-base-v4.1.3.tar.gz`, publish its sources at the same place. The GPL asks for this.

## To change a copy

1. Change the file, and write the change in this text.
2. Run `third_party/verify.sh --write`.
