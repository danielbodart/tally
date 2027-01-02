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

## The firmware of Logitech

An install needs one more file: the firmware 4.15.330 of Logitech. Its licence does not let us share it, so it is not here.

- `./run harmony prepare` downloads it from the server of Logitech. On 2 January 2027 that server still had it.
- If that fails, it takes the copy in `danielbodart/tally-archive`. That repository is private: use your own copy, with `TALLY_FIRMWARE_COPY=OWNER/REPOSITORY`, or give the file.
- [`logitech.sha256`](harmony-ng/logitech.sha256) has its checksum. The same file is for the Touch, Ultimate, Ultimate One, Ultimate Home, Elite and 950.

## The ready programs

| File | What it is | Licence |
|---|---|---|
| `harmony-ng/harmony-remote-base-v4.1.3.tar.gz` | The kernel, the root file system, BusyBox and dropbear, from the release v4.1.3 | GPL-2.0, LGPL-2.1, MIT |
| `harmony-ng-rf-dongle/harmony-ng-rf-dongle-v0.2.1*` | The firmware of the dongle, as a DFU package and as a hex file | MIT, BSD-3-Clause, Apache-2.0 |

The GPL asks for the sources at the same place. The release [`harmony-sources-v4.1.3`](https://github.com/danielbodart/tally/releases/tag/harmony-sources-v4.1.3) of tally has them. Our patches, drivers and build scripts are in this directory.

## How to use it

1. Check the copies: `./run third-party`.
2. Make a folder for an install: `./run harmony prepare DIR`. Then do the [stages](../docs/harmony-remote.md#stages) in that folder.

An install does not need the next two steps. They need a folder ARCHIVE with the files of [`archive.sha256`](harmony-ng/archive.sha256): the sources, and the compilers from Bootlin.

- Build the kernel and the root file system: `third_party/harmony-ng/rebuild.sh ARCHIVE OUT`. This needs Docker, and the internet for the packages of Ubuntu. On 2 January 2027 the result was the same as the release, byte for byte.
- Build the firmware of the dongle: `third_party/harmony-ng-rf-dongle/rebuild.sh ARCHIVE OUT`. The result was the same as the release too. To make the DFU package from it, you need `nrfutil`.

## To change a copy

1. Change the file, and write the change in this text.
2. Run `third_party/verify.sh --write`.
