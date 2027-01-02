# Third-party notices

Some built-in icons of tally come from other icon sets, and some parts of the program for the Harmony remote come from Harmony-NG. The icon files are in [`look/theme/icons/`](look/theme/icons/). Each file keeps its source and its licence in a comment. tally keeps only the paths of a file when it draws a key. Thus the comment does not go into a face.

## Trademarks

The logos are trademarks of their owners: Sky, Google, Nintendo Switch, PlayStation, Steam, Blu-ray Disc and DVD. Steam is a trademark of Valve Corporation. Blu-ray Disc is a trademark of the Blu-ray Disc Association. DVD is a trademark of DVD Format/Logo Licensing Corporation. tally uses them only to name the device that a key controls. tally has no connection to these owners.

## Simple Icons

- Icons: `sky` (Simple Icons `sky`), `playstation` (Simple Icons `playstation`) and `steam` (Simple Icons `steam`).
- Source: Simple Icons 16.42.0 (`steam`: the version on simpleicons.org on 30 December 2026), <https://simpleicons.org>, <https://github.com/simple-icons/simple-icons>.
- Licence: CC0 1.0 Universal, <https://creativecommons.org/publicdomain/zero/1.0/>. CC0 does not give trademark rights.
- Changes: the `sky` and `playstation` files have a viewBox 1.2 times smaller, with the same centre. The paths do not change.

## Lucide

- Icon: the Gamepad key in `examples/avdeck/layout.json` (Lucide `gamepad-2`).
- Source: Lucide 1.98.0, <https://lucide.dev>, <https://github.com/lucide-icons/lucide>.
- Licence: ISC. The text follows.

```text
ISC License

Copyright (c) 2026 Lucide Icons and Contributors

Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted, provided that the above
copyright notice and this permission notice appear in all copies.

THE SOFTWARE IS PROVIDED "AS IS" AND THE AUTHOR DISCLAIMS ALL WARRANTIES
WITH REGARD TO THIS SOFTWARE INCLUDING ALL IMPLIED WARRANTIES OF
MERCHANTABILITY AND FITNESS. IN NO EVENT SHALL THE AUTHOR BE LIABLE FOR
ANY SPECIAL, DIRECT, INDIRECT, OR CONSEQUENTIAL DAMAGES OR ANY DAMAGES
WHATSOEVER RESULTING FROM LOSS OF USE, DATA OR PROFITS, WHETHER IN AN
ACTION OF CONTRACT, NEGLIGENCE OR OTHER TORTIOUS ACTION, ARISING OUT OF
OR IN CONNECTION WITH THE USE OR PERFORMANCE OF THIS SOFTWARE.
```

## Font Awesome Free

- Icons: `google` (Font Awesome Free brands `google`) and `disc` (Font Awesome Free solid `compact-disc`).
- Source: Font Awesome Free 7.3.1 by @fontawesome, <https://fontawesome.com>. Copyright 2026 Fonticons, Inc.
- Licence: Creative Commons Attribution 4.0 International (CC BY 4.0), <https://creativecommons.org/licenses/by/4.0/>. See <https://fontawesome.com/license/free>.
- Changes: tally draws the paths in one colour, with a margin of 2 units on each side of a 24-unit grid.

## Bootstrap Icons

- Icons: `nintendo-switch` (Bootstrap Icons `nintendo-switch`) and `pc` (Bootstrap Icons `pc-display`).
- Source: Bootstrap Icons 1.13.2, <https://icons.getbootstrap.com>, <https://github.com/twbs/icons>.
- Licence: MIT. The text follows.

```text
The MIT License (MIT)

Copyright (c) 2019-2024 The Bootstrap Authors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in
all copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
THE SOFTWARE.
```

## Wikimedia Commons

- Icons: `bluray` (the Blu-ray Disc logo, without the text) and `dvd` (the DVD logo, without the TM mark).
- Sources: `bluray`: <https://commons.wikimedia.org/wiki/File:Blu_ray_logo.png>. tally traced the PNG file into one SVG path with potrace. `dvd`: <https://commons.wikimedia.org/wiki/File:DVD_logo.svg>.
- Licence: public domain. Wikimedia Commons marks the files as not copyrighted, but trademarked.
- Changes: the `dvd` file has a viewBox 1.3 times smaller, with the same centre. The path does not change.
- Blu-ray Disc is a trademark of the Blu-ray Disc Association. DVD is a trademark of DVD Format/Logo Licensing Corporation.

## Harmony-NG

- Parts in the program for the Harmony remote ([`remote/`](remote/)):
  - the points of the battery curve, in `remote/src/info.zig`,
  - the settings of the vibration chip, in `remote/src/motor.zig`,
  - the search for the clock of the IR carrier, in `remote/src/ir.zig`,
  - the messages of the radio chip, in `remote/src/radio.zig`.
- Parts in tally: the messages of the RF dongle, in `driver/harmonyrf`.
- Source: <https://github.com/Harmony-NG/harmony-ng>, and for the dongle its firmware, which has the same licence and "Copyright (c) 2026 Harmony-NG".
- Licence: MIT. The text follows.
- Changes: written again in Zig and Go.
- The directory [`third_party/`](third_party/README.md) has copies of the install tools, the kernel parts and the firmware of the dongle. The kernel parts are under the GPL-2.0. They are not in the `tally` binary.

```text
MIT License

Copyright (c) 2026 iranl and contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Go modules

The `tally` binary contains these Go modules. The files of the remote's tests also have the public vectors of `flynn/noise`.

### github.com/flynn/noise

```
Flynn® is a trademark of Prime Directive, Inc.

Copyright (c) 2015 Prime Directive, Inc. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Prime Directive, Inc. nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### golang.org/x/crypto and golang.org/x/sys

```
Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### github.com/godbus/dbus

```
Copyright (c) 2013, Georg Reinke (<guelfey at gmail dot com>), Google
All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions
are met:

1. Redistributions of source code must retain the above copyright notice,
this list of conditions and the following disclaimer.

2. Redistributions in binary form must reproduce the above copyright
notice, this list of conditions and the following disclaimer in the
documentation and/or other materials provided with the distribution.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
HOLDER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT LIMITED
TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE, DATA, OR
PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY THEORY OF
LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING
NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```

### github.com/jfreymuth/pulse

```
MIT License

Copyright (c) 2019 Johann Freymuth

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## tally

The other icons are tally's own, under the MIT licence of tally: `monitor`, `power`, `bulb`, `back`, `up`, `down`, `left`, `right`, `ok`, `home`, `rewind`, `fast-forward`, `stop`, `play-pause`, `menu` and `info`.
