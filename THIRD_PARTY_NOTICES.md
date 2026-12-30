# Third-party notices

Some built-in icons of tally come from other icon sets, and some parts of the program for the Harmony remote come from Harmony-NG. The icon files are in [`look/theme/icons/`](look/theme/icons/). Each file keeps its source and its licence in a comment. tally keeps only the paths of a file when it draws a key. Thus the comment does not go into a face.

## Trademarks

The logos are trademarks of their owners: Sky, Google, Nintendo Switch, PlayStation, Steam, Blu-ray Disc and DVD. Steam is a trademark of Valve Corporation. Blu-ray Disc is a trademark of the Blu-ray Disc Association. DVD is a trademark of DVD Format/Logo Licensing Corporation. tally uses them only to name the device that a key controls. tally has no connection to these owners.

## Simple Icons

- Icons: `sky` (Simple Icons `sky`), `playstation` (Simple Icons `playstation`) and `steam` (Simple Icons `steam`).
- Source: Simple Icons 16.42.0 (`steam`: the version on simpleicons.org on 30 December 2026), <https://simpleicons.org>, <https://github.com/simple-icons/simple-icons>.
- Licence: CC0 1.0 Universal, <https://creativecommons.org/publicdomain/zero/1.0/>. CC0 does not give trademark rights.
- Changes: the `sky` and `playstation` files have a viewBox 1.2 times smaller, with the same centre. The paths do not change.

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

## tally

The other icons are tally's own, under the MIT licence of tally: `monitor`, `power`, `bulb`, `back`, `up`, `down`, `left`, `right`, `ok`, `home`, `rewind`, `fast-forward`, `stop`, `play-pause`, `menu` and `info`.
