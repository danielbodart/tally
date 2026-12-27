# 04 — Library gaps in Go: SVG rendering, Blackmagic ATEM, Elgato Stream Deck

Date: 2026-12-26.
Method: I cloned each candidate into its own directory under
`/tmp/claude-1000/s/721201628356/scratchpad/goport/src/<owner>__<name>/repo`. I read `go.mod`, `go.sum`, the README and the code.
I did not run any build, test or `go mod graph`. Dependency counts come from `go.mod` and `go.sum`.
"Modules in go.sum" counts unique module paths. This number is an upper bound for what `go get` can fetch.

Related reports in this folder: `01-libraries.md` (Stream Deck review in depth), `03-go-building-blocks.md` (rendering options for the port).

---

## 0. Summary

| Area | Real gap? | Recommended action | Rough size | Dependency stance | Order |
|---|---|---|---|---|---|
| SVG rasteriser with text | **Yes, large.** No Go renderer approaches resvg. Many 2026 subset renderers exist, none has good text and none publishes resvg test-suite results. | Port: use resvg as WASM in wazero (see 03), or an internal tally subset renderer. Later: a new public library that ports the usvg/resvg design and runs the resvg test suite. | tally subset: 2–3k lines. Full library: 25–40k lines plus tests, if shaping comes from go-text/typesetting. Add 30–50k lines if you also write your own OpenType parser and shaper. | Stdlib + `golang.org/x/image` (sfnt, vector, draw). Shaping: `github.com/go-text/typesetting` (needs only x/image at run time), or your own shaper. | Library after the port. Start it from the tally subset. |
| Blackmagic ATEM | **Yes, medium.** Go clients are small, old or transport-only. The TypeScript reference has about 15k lines. | Internal package for tally (fade to black only). Then, if you want, a focused public library that can grow: transport + state + common commands. Not a full clone of atem-connection at first. | tally: 600–1,000 lines. Focused library: 6–10k lines. Full: 20–30k lines. | Stdlib only. This is easy: the protocol is UDP and binary. | Internal package in the port. Library is optional, after the port. |
| Elgato Stream Deck | **Small.** Two pure-Go, no-cgo libraries exist (rafaelmartins, NJannasch). Both have gaps, but the protocol is small. | Own small library for the Plus (as 01 recommends), with `rafaelmartins.com/p/usbhid` or your own hidraw code. Grow models only when you have the hardware. | Plus only: 600–900 lines. All models: 2–3k lines. Own HID layer: 300 lines Linux, 500 lines Windows. | Stdlib only is possible. `golang.org/x/sys/windows` helps on Windows but is not required. | First: the port needs it on day one. |

---

## 1. SVG rendering in Go

### 1.1 What tally needs

tally writes its SVG itself (`~/Projects/tally/src/render/*.ts`). It does not read SVG from other sources. The templates use only:

- `<svg>` (root and nested, with `x`, `y`, `width`, `height`, `viewBox`), `<g transform="translate() scale()">`.
- `<rect>` with `rx`, `<circle>`, `<path>` (icon paths on a 24-unit grid, with arcs).
- Fill, `fill-opacity`, stroke with `stroke-width`, round caps and round joins.
- `<clipPath>` with one rounded rect.
- `<image href="data:image/jpeg|png;base64,...">` with `preserveAspectRatio="xMidYMid slice"`.
- `<text>` with one family (Barlow Condensed, weights 500/600/700), `font-size`, `font-weight`, `letter-spacing` and kerning. The fonts keep kerning only in GPOS. GSUB has `liga` (see 03 §1.1).

No gradients, masks, patterns, filters, CSS, `<use>`, `<tspan>` or `text-anchor`. tally computes all text positions itself.

Conclusion: tally needs a narrow subset. It also does not need an SVG parser, because it creates the SVG. A Go port can draw the same scene through a small Go API. It can keep SVG only for the `tally render` mock-ups.

### 1.2 Candidates

Line counts are non-test Go code. "Modules" = unique module paths in `go.sum`.

| Library | Licence | Activity | cgo | Direct deps (modules in go.sum) | Coverage, short |
|---|---|---|---|---|---|
| [srwiley/oksvg](https://github.com/srwiley/oksvg) + [rasterx](https://github.com/srwiley/rasterx) | BSD-3 | Active again: v0.1.0 on 2026-12-12, last commit 2026-12-17 | No | rasterx, x/image, x/text (4) | Paths, shapes, strokes (good stroker, extra join modes), linear/radial gradients, opacity, `<use>`. **No** `clipPath`, `mask`, `pattern`, `filter`, `<image>`. New in Dec 2026: `<text>`/`<tspan>`/`textPath`, **but fonts only in TTX (XML) format**, no TTF/OTF parser, no GSUB/GPOS shaping (kerning from the TTX). Root `preserveAspectRatio` not applied. |
| [go-gfx/oksvg](https://github.com/go-gfx/oksvg) (fork) | BSD-3 | 14 commits, 2026-10-19 to 2026-12-11, one author | No | rasterx, x/image, x/net, x/sys, x/text | oksvg (2022 base) plus `clipPath`, `fill-rule`, arc fixes. Checked against Chrome. No text, no `<image>`, no mask. |
| [fyne-io/oksvg](https://github.com/fyne-io/oksvg) | BSD-3 | Fyne's private fork for icons | No | — | Icon subset for Fyne. Not checked in depth. |
| [tdewolff/canvas](https://github.com/tdewolff/canvas) `ParseSVG` | MIT | Very active (2026-12-16) | No (core) | **116 modules** in go.sum; go.mod lists Fyne, Gio, GL, GLFW, gonum/plot, minify, and more | Strong 2D library (paths, strokes, text with HarfBuzz shaping through go-text, PDF/SVG/raster output). Its SVG **reader** is small (1,540 lines): shapes, paths, gradients, markers, patterns, `<style>`. **No** `clip-path`, `<image>`, `letter-spacing`, `font-weight`, `opacity`. |
| [kanrichan/resvg-go](https://github.com/kanrichan/resvg-go) | **GPL-3.0** | Last code change 2023-10; wazero bump 2026-01 | No (WASM in wazero) | wazero, x/sys (2) | Full resvg, but **resvg 0.35.0 (2023)** and a pre-built 783 KB `resvg.wasm.gz` blob. GPL is a problem for an MIT tally. The blob is opaque. Do not adopt. Build your own WASM instead (03 recommends this). |
| [xo/resvg](https://github.com/xo/resvg) | MIT | — | **Yes** (Rust C API) | — | Wrapper. README lists "Rewrite as pure Go" as a TODO. |
| [ajstarks/svgo](https://github.com/ajstarks/svgo) | **CC-BY-4.0** | Last commit 2021-10 | No | 14 in go.sum (tools only) | **Writer only.** It generates SVG; it does not render. Not relevant. |
| [go-text/typesetting](https://github.com/go-text/typesetting) | Unlicense or BSD-3 | Very active (commit today, 2026-12-26) | No | x/image at run time; `typesetting-utils` only for `go:generate` and tests | **Not a renderer.** OpenType parser (TrueType, CFF, bitmap), a HarfBuzz port (about 23k lines), font scanning, bidi, line breaking. Used by Gio and Fyne. This is the text part a Go SVG renderer needs. |
| [Blue-Mink/gosvg](https://github.com/Blue-Mink/gosvg) | MIT | 177 commits, 2026-11-07 to 11-28, one author, docs in Chinese | No | x/image, x/sys, x/text | Best feature list of the new ones: shapes, gradients, `clipPath`, `mask`, `marker`, `pattern`, `<image>` (data URI), `<text>`/`<tspan>`, CSS selectors. Text uses `x/image/font/opentype` with **hinted** kerning, no GSUB. **No** `letter-spacing`, no filters, no `textPath`. Measured against cairosvg (median IoU 0.998 on 117 icons), not against the resvg suite. A vendored rasterx copy. |
| [iamshiqing/svgoimg](https://github.com/iamshiqing/svgoimg) | MIT | 13 commits, 2026-03 to 2026-12 | No | **None** (stdlib only) | Shapes, gradients, `clipPath`, `mask`, `marker`, `pattern`, `<image>` with `preserveAspectRatio`, CSS. **No text.** |
| [jilieryuyi/go-svg](https://github.com/jilieryuyi/go-svg) | MIT | **200+ commits in one day (2026-12-25)**, 38k lines, "experimental" | No | **None** (stdlib only) | Large claimed coverage: clip, mask, pattern, markers, many filter primitives. **No text.** AA is 4×4 sub-sample coverage (16 levels). Machine-written; no track record. |
| [excitoon/coolsvg-go](https://github.com/excitoon/coolsvg-go) | MIT | 21 commits, 2026-08-11 to 08-12 | No | x/image, x/net, x/text | oksvg-like API for huge canvases, CMYK, 16-bit, TIFF. Correct clip scoping. No text. |
| [gogpu/gg](https://github.com/gogpu/gg) `svg` package | MIT | Active, 15 authors | No (software path) | wgpu, naga, goffi and more | Icon subset only (shapes, paths, transforms). GPU library; too heavy. |
| [pgavlin/svg2](https://pkg.go.dev/github.com/pgavlin/svg2) | — | — | No | — | Self-described work in progress; no radial gradients, patterns or units. |

### 1.3 Is the earlier claim true?

Yes, with one correction. The claim "Go has no SVG renderer of resvg quality" is true. The correction: Go is not empty. In 2026 at least six new subset renderers appeared (gosvg, svgoimg, go-svg, coolsvg-go, the go-gfx oksvg fork, oksvg v0.1.0). This shows demand. But:

1. **None has real text.** Only oksvg (TTX fonts only) and gosvg (hinted kern, no GSUB, no `letter-spacing`) render `<text>` at all. None uses a HarfBuzz-class shaper. None supports font fallback, `text-anchor` on shaped runs, `textPath` with shaping, or vertical text.
2. **None publishes results against the resvg test suite** (about 1,860 SVG tests; see 1.5). The only published comparisons are gosvg against cairosvg on icons, and go-gfx/oksvg against Chrome on clip cases.
3. **Most are new and from one author.** Several read as machine-written in days (go-svg: 200 commits in one day). They have no users or track record. For a supply-chain-strict user, that is a risk of its own.
4. **None of them can render tally's templates as-is.** svgoimg is the closest without text. gosvg is the closest with text, but it lacks `letter-spacing` and GSUB, and its kerning is hinted.

### 1.4 Anti-aliasing and speed

- `golang.org/x/image/vector` computes exact area coverage (signed-area accumulation, as in font-rs). It has an SSE path on amd64. AA quality is as good as tiny-skia's (resvg's rasteriser) or better. It has **no stroker** and only the non-zero rule.
- rasterx has a good stroker (caps, joins, miter limit, dashes) and uses x/image/vector or its own scanner.
- go-svg uses 4×4 sampling: 16 coverage levels. Edges band visibly on large shapes.
- Speed: I did not run benchmarks (no code execution). For tally the scenes are 120×120 keys and a 800×100 strip. Any of these renderers is fast enough. 03 measured resvg-js at 0.3–0.7 ms per key.

### 1.5 resvg and its test suite

- resvg now lives at [linebender/resvg](https://github.com/linebender/resvg). Version 0.51.0. Last commit 2026-12-26.
- Licence: **MIT OR Apache-2.0** (`LICENSE-MIT`, `LICENSE-APACHE`, workspace licence for all crates). A port of its design and a copy of its tests are allowed. Keep the copyright notice.
- Test suite: `crates/resvg/tests/tests/`, under the same licence. I counted SVG files per area: filters 419, masking 112, painting 326, paint-servers 173, shapes 133, structure 273, **text 425**. Total 1,861. Each test is a 200×200 SVG with a reference PNG.
- Test fonts: `crates/resvg/tests/fonts/`, each with its own licence (OFL, Apache-2.0, MIT). All allow redistribution.
- The reference PNGs are resvg's own output, checked by hand. A Go port must compare with a tolerance (per-pixel delta and a count limit), not byte for byte.
- Code size (Rust, non-test): usvg 18.3k lines (text layout 3.2k), svgtypes 5.2k, resvg 2.0k. Plus tiny-skia (rasteriser, external crate), a filter crate (`filtra`), and the text stack (`parley_engine`, `skrifa`, `fontdb`). resvg moved from rustybuzz to parley/skrifa in recent versions.

### 1.6 Scope of a full Go library

The usvg design is the right model. It has three stages:

1. **Parse and resolve** (usvg): XML, CSS, presentation attributes, inheritance, units, `use`/`symbol` expansion, paint servers, `switch`, and text layout. The output is a small tree: groups (transform, opacity, clip, mask, filters), paths (fill, stroke), images. Text becomes paths at this stage.
2. **Render** (resvg): walk the tree, rasterise paths, composite groups in layers, apply clips, masks and filters.
3. **Raster primitives** (tiny-skia): path geometry, flattening, stroking, dashing, AA fill, gradients, patterns, blend modes, pixmaps.

Parts and rough Go sizes (non-test lines), assuming go-text/typesetting does font parsing and shaping:

| Part | Go stdlib / x help | Rough lines | Difficulty |
|---|---|---|---|
| XML parsing | `encoding/xml` (stdlib) | 300 | Low |
| CSS subset (selectors, specificity, `style`) | none | 1,500 | Medium |
| Attribute types: colours, lengths, transforms, path data, numbers (svgtypes) | none | 3,000 | Low, but many edge cases |
| Tree resolution (usvg core: inheritance, `use`, units, viewport, `preserveAspectRatio`) | none | 6,000 | Medium |
| Path geometry, curve flattening, bounding boxes | none | 2,000 | Medium |
| Stroker and dasher | none (x/image/vector has none) | 2,000 | High (joins, caps, degenerate cases) |
| Rasteriser with AA, non-zero and even-odd | `x/image/vector` (non-zero only) | 500 to wrap, or 1,500 own | Medium |
| Paint: solid, linear/radial gradients (focal), patterns | none | 1,500 | Medium |
| Compositing, group opacity, clip paths, masks | `image/draw` (only Over/Src) | 1,500 | Medium |
| Images: PNG, JPEG, GIF data URIs, nested SVG | `image/png`, `image/jpeg`, `image/gif`; `x/image/draw` for scaling | 800 | Low |
| Filters: 17 primitives, regions, linearRGB | none | 5,000 | **High** (419 tests, exact region rules) |
| Text layout: `text`, `tspan`, `textPath`, anchors, baselines, `letter-spacing`, `word-spacing`, decorations, writing modes, bidi, font matching and fallback | go-text/typesetting | 5,000 | **Very high** (425 tests) |
| Test harness for the resvg suite, PNG diff | stdlib | 500 | Low |
| **Total** | | **about 30k** (range 25–40k) | |

Without go-text/typesetting, add an OpenType parser (cmap, glyf, CFF/CFF2, hmtx, GPOS, GSUB, GDEF, fvar/gvar for variable fonts, colour tables for emoji) and a shaper. That is about 30–50k more lines. The standard library has no OpenType parser. `golang.org/x/image/font/sfnt` reads outlines, cmap and **GPOS pair kerning only** (`Font.Kern`), with no GSUB and no shaping. It is enough for Latin text without ligatures. It is not enough for resvg-level text.

### 1.7 The hardest parts

1. **Text.** Shaping is solved in Go by go-text/typesetting. The hard part left is SVG text layout: per-character `x`/`y`/`dx`/`dy`/`rotate`, `textPath`, `text-anchor` over many spans, baselines, bidi, font fallback. resvg has 425 text tests. Expect this to take the most time.
2. **Filters.** Many primitives, colour spaces, primitive subregions, and exact edge rules. 419 tests. The work is large but mechanical.
3. **Stroker robustness.** Round and miter joins on tight curves, zero-length segments, dashes. Small differences fail many tests.
4. **Pixel parity.** AA rounding and gradient interpolation differ from tiny-skia. The test harness needs a tolerance, and some tests will fail on 1–2 grey levels.

### 1.8 Is a port of the resvg design sensible?

Yes.
- The licence allows it (MIT/Apache).
- The test suite is the main value. It gives a measurable target ("passes N of 1,861"). No Go renderer publishes such a number. This number is the best way to stand out from the many new subset renderers.
- Port the design and the behaviour, not the code line by line. Go has no `enum`/trait style that maps 1:1, and tiny-skia is a Skia port with its own complexity.
- Use `x/image/vector` for coverage first. Replace it only if parity needs it.

### 1.9 Staged plan

1. **Stage 0 — tally port (now).** Use resvg in WASM (03), or a tally-only internal package. With the internal package: rects, circles, paths with arcs, round-cap strokes, translate/scale, one rounded-rect clip, data-URI images with `slice`, and text with go-text/typesetting plus letter spacing. 2–3k lines. Keep the SVG strings as the input format, so you can compare each key against resvg output (record the oracle PNGs once; do not run resvg in tests).
2. **Stage 1 — library skeleton.** Split the code into `svg/parse`, `svg/tree` (usvg-like), `raster`, `render`. Add the resvg-suite harness. Report a pass rate from day one, even if it is 10%.
3. **Stage 2 — shapes, structure, painting, paint servers, masking** (about 1,000 tests). This makes it useful for icons and charts. Target 90% in these areas.
4. **Stage 3 — text** (425 tests), on go-text/typesetting.
5. **Stage 4 — filters** (419 tests).
6. **Stage 5 — publish 1.0** with the pass rate per area in the README, fuzzing of the parser, and resource limits (no external fetches by default).

Dependency stance: stdlib, `golang.org/x/image`, and `github.com/go-text/typesetting` (which itself needs only x/image at run time). If you want zero non-`x` dependencies, the cost is your own shaper. I do not recommend that; go-text/typesetting is a well-run, multi-author project used by Gio and Fyne.

### 1.10 Verdict

There is a real gap. A dependency-light, high-quality Go SVG rasteriser with real text and published resvg-suite results does not exist. It is a large project (about 30k lines plus tests, many months of part-time work even with agents). The test suite makes it tractable and measurable. Do not block the tally port on it.

---

## 2. Blackmagic ATEM in Go

### 2.1 What tally needs

`~/Projects/tally/src/atem.ts` (54 lines) uses only: connect with reconnect, `connected`/`disconnected` events, the state `video.mixEffects[0].fadeToBlack` (`inTransition`, `isFullyBlack`), and the command `fadeToBlack(0)`.

### 2.2 Existing Go clients

| Library | Licence | Activity | Size (Go lines) | Deps | Coverage |
|---|---|---|---|---|---|
| [mraerino/atem-go](https://github.com/mraerino/atem-go) | MIT | 10 commits, 2020-06 to 2023-01 | 1,871 | netlify-commons, logrus, pkg/errors, testify, x/tools: **111 modules in go.sum** | "Early stages". State for version, topology, ME config, program/preview, inputs, aux, media player. Transitions, keyers, DSK, FTB, macros: not implemented. |
| [joshxtra/atem-go](https://pkg.go.dev/github.com/joshxtra/atem-go) | MIT | Fork of mraerino; last commit 2026-05-27 | 2,365 | Same heavy set (181 lines in go.sum) | Adds keyer DVE and some more. Still small. |
| [HeyJ0e/atem-connection-go](https://github.com/HeyJ0e/atem-connection-go) | Apache-2.0 | 16 commits, 2025-05-29 to 06-03 | 862 | **None** (stdlib only) | **Transport only:** session handshake, sequence numbers, ACKs, resend, as a `net.Conn`. Does not parse commands. Used in production on a Constellation 4K. |
| [bdogan/go-atem](https://github.com/bdogan/go-atem) | — | 2018-11 only | 969 | — | Old. Basic state. |

### 2.3 Reference implementations

| Library | Language | Licence | Status | Notes |
|---|---|---|---|---|
| [atem-connection](https://github.com/Sofie-Automation/sofie-atem-connection) | TypeScript | MIT | Very active (3.11.1; 4.0 nightly 2026-11-20) | 15,078 non-test lines: commands 8.1k (147 files, 225 command names), state 1.2k, socket/lib + data transfer 4.6k. 103 test files, including **recorded state dumps from real switchers** (1M/E, 2M/E, 4M/E, Constellation, several firmware versions). Used by Sofie and by [Bitfocus Companion's ATEM module](https://github.com/bitfocus/companion-module-bmd-atem). Firmware 8.0+ is the main target. |
| [LibAtem](https://github.com/LibAtem/LibAtem) | C# | **LGPL-3.0** | Slow | "Not yet complete". Missing parts of macros, audio and camera control. |
| [PyATEM](https://pypi.org/project/pyatem/) | Python | **LGPL-3.0** | 0.10.0, 2024-03 | Includes USB protocol support and a GTK app. |
| [SKAARHOJ protocol notes](https://www.skaarhoj.com/fileadmin/BMDPROTOCOL.html) | Doc | — | Old | The original reverse-engineering notes. Partly outdated; atem-connection is now the better reference. |

Licence note: atem-connection (MIT) is the only reference that is safe to port closely and whose test fixtures you can copy. Do not port LibAtem or PyATEM code into an MIT library (LGPL).

### 2.4 What "full-featured" means

- **Transport:** UDP 9910, handshake, ACK and resend, keepalive, reconnect, command batching.
- **State model:** device info and topology; video mode; inputs and their names; per M/E: program, preview, transition settings (mix, dip, wipe, DVE, stinger), transition position, upstream keyers (luma, chroma, advanced chroma, pattern, DVE, fly keyframes), fade to black; downstream keyers; aux outputs; colour generators; SuperSource; media players and media pool (stills, clips); macros (list, run, record); classic audio mixer and Fairlight (inputs, EQ, dynamics, master, monitor, levels); multiviewer layout and labels; tally; settings; camera control; recording, streaming and live-stats on Mini Pro/Extreme; display clock; timecode.
- **Data transfer:** upload and download of stills, clips, audio, macros, multiviewer labels. This needs a queue, locks and chunking. Label upload needs text rendering (atem-connection uses FreeType here).
- **Change events:** which state paths changed, so a UI can update.

Size estimate in Go: full parity is 20–30k lines plus tests. A focused core (transport, state framework, switcher, transitions, FTB, DSK/USK on-air, aux, macros run, audio levels, recording/streaming status) is 6–10k lines.

### 2.5 Demand

Modest but real. Users would be: Go-based broadcast and church/school AV tools, home labs and streamers who write Go, tally light systems, hardware panel makers, and single-binary bridges (MQTT, HTTP, MIDI to ATEM). Companion and Sofie are Node and will keep using atem-connection. A good Go library would be the only usable one in Go, because the current ones are small or transport-only. I found no Go project with many users that waits for such a library. Do not expect a large community.

### 2.6 Recommendation

1. **In the port:** an internal package `internal/atem`: transport (about 400 lines; read HeyJ0e's design, Apache-2.0, stdlib only), command framing, the FTB state commands, and the FTB "auto" command. 600–1,000 lines with tests against captured packets.
2. **Shape it to grow:** a command registry (4-character name → decode/encode), a typed state tree, change paths. Copy the recorded device dumps from atem-connection (MIT, keep the notice) as test fixtures.
3. **Later, optional:** extract it as a focused public library. Add command families by demand, Mini Pro recording/streaming first, because you have that device. A full clone of atem-connection is only worth it if real users appear.

Dependency stance: stdlib only. Nothing in this protocol needs more.

---

## 3. Elgato Stream Deck in Go

Report 01 reviews this in depth. Short version here.

### 3.1 Existing libraries

| Library | Licence | Activity | cgo | Deps | Models | Plus features |
|---|---|---|---|---|---|---|
| [rafaelmartins.com/p/streamdeck](https://git.rafaelmartins.com/rafaelmartins/streamdeck) (GitHub mirror [rafaelmartins/streamdeck](https://github.com/rafaelmartins/streamdeck)) | BSD-3 | 2025-07 to 2026-09, one author, moved to Forgejo | **No** | `rafaelmartins.com/p/usbhid`, x/image, purego (macOS only) — 3 modules | Mini, MK.2 (+ Original V2 alias), **Plus**, Neo. Not XL, Original, Pedal, Studio, Plus XL. | Dials (press, rotate), touch tap, long, swipe, strip images. |
| [NJannasch/streamdeck-go](https://github.com/NJannasch/streamdeck-go) | MIT | **3 commits, one day (2026-09-13)** | **No** | `buglloc/usbhid`, x/image, purego — 3 modules | Claims 17 models including Plus, Plus XL, Neo, Studio, Pedal. Only MK.2 tested on hardware. | Dials, touch tap/long/drag, strip images. |
| [SKAARHOJ/go-streamdeck](https://github.com/SKAARHOJ/go-streamdeck) | MIT | Active | **Yes** (hidapi) | freetype, gift, atomic, logger and more | Many, including Plus | Yes |
| [unix-streamdeck/driver](https://github.com/unix-streamdeck/driver) | MIT | 2026-08 | **Yes** (bearsh/hid) | imaging, x/image, x/sys | Many, including Plus and Plus XL | Yes |
| [dh1tw/streamdeck](https://github.com/dh1tw/streamdeck) | MIT | 2025-09 | **Yes** (bearsh/hid) | 32 modules in go.sum | Original, MK.2, XL, Mini | No |
| [KarpelesLab/streamdeck](https://github.com/KarpelesLab/streamdeck) | MIT | 2023-04 (fork of dh1tw) | No ([KarpelesLab/hid](https://github.com/KarpelesLab/hid), pure Go, last push 2021) | 7 modules | Older models | No |
| [magicmonkey/go-streamdeck](https://github.com/magicmonkey/go-streamdeck) | MIT | 2023-01 | **Yes** (karalabe/hid) | freetype, gift, imaging | Older models | No |
| [muesli/streamdeck](https://github.com/muesli/streamdeck) | MIT | 2023-04 | **Yes** (karalabe/hid) | 20 modules | Older models | No |
| [Luzifer/streamdeck](https://github.com/Luzifer/streamdeck) | Apache-2.0 | Active | **Yes** (sstallion/go-hid = hidapi) | imaging and more | Mini, Original V2, XL | No |
| [Doridian/go-streamdeck](https://github.com/Doridian/go-streamdeck) | MIT | Fork | Mixed (karalabe/hid and KarpelesLab/hid) | 3 direct | Older models | No |

HID without cgo:
- Linux: hidraw with `open`, `read`, `write` and an `ioctl` for feature reports. Both pure-Go HID packages ([rafaelmartins/usbhid](https://github.com/rafaelmartins/usbhid), BSD-3; [buglloc/usbhid](https://github.com/buglloc/usbhid), BSD-3, a fork of it) do this in about 260–300 lines with `syscall` only.
- Windows: `hid.dll`, `setupapi.dll` and overlapped `WriteFile` through `syscall` (about 480–500 lines). rafaelmartins uses stdlib `syscall` only; buglloc adds `golang.org/x/sys/windows`.
- macOS: IOKit through purego. This is the only place purego is needed.

### 3.2 Gaps

- No pure-Go library covers all current models with hardware testing.
- Report 01 found defects that matter for tally: NJannasch drops events when a channel is full (lost key release breaks long press), and no library lets you send pre-encoded JPEG to a strip region. stdlib `image/jpeg` writes only 4:2:0 chroma, which smears saturated colours (01 §1, §3).
- The protocol is small. Elgato documents the HID protocol for the Plus and newer models. A model is mostly a table entry: key count, image size, format, rotation, report layout.

### 3.3 Verdict

The gap is **small**. A complete, dependency-free, well-tested library would be nice, but it is a 2–3k-line project and good pure-Go code already exists to learn from. Do what 01 recommends: a small own library, Plus first, with pre-encoded image input and one lossless, ordered event stream. Use `rafaelmartins.com/p/usbhid` behind an interface, or write the hidraw part yourself (about 300 lines, stdlib only). Add models only when you can test them on hardware. Publish it if you like, but do not expect it to fill a big need.

---

## 4. Recommendation and order

| Order | Area | Gap | Action | Size | Dependencies |
|---|---|---|---|---|---|
| 1 | Stream Deck | Small | Own small library (Plus first), as 01 says. HID: rafaelmartins/usbhid or own hidraw. | 600–900 lines (Plus), 2–3k (all models) | Stdlib (+ optional `x/sys/windows`) |
| 2 | ATEM | Medium | Internal package for FTB, built with a command registry and state tree so it can grow. | 600–1,000 lines | Stdlib only |
| 3 | SVG (port) | — | resvg in WASM (03), or an internal subset renderer on x/image + go-text/typesetting. | 2–3k lines (subset) | x/image, go-text/typesetting (or wazero for WASM) |
| 4 (after port) | SVG library | **Large** | New public library: usvg/resvg design, resvg test suite (MIT/Apache) as the target, published pass rate. | ~30k lines + tests | Stdlib, x/image, go-text/typesetting |
| 5 (optional) | ATEM library | Medium | Extract the internal package; add Mini Pro recording/streaming, then other families on demand. | 6–10k lines (focused) | Stdlib only |

Honest notes:
- The SVG library is the only one of the three with a large, clear gap and wide demand (thumbnailers, chart and report servers, GUI toolkits, PDF tools). It is also by far the largest.
- The ATEM library fills a real gap in Go, but for a small audience.
- The Stream Deck gap is small. Build only what tally needs, well.

## 5. Sources

- resvg: https://github.com/linebender/resvg (licence files, `crates/resvg/tests/`, `crates/*/Cargo.toml`)
- oksvg: https://github.com/srwiley/oksvg (README, CHANGELOG v0.1.0), rasterx: https://github.com/srwiley/rasterx
- go-gfx/oksvg: https://github.com/go-gfx/oksvg
- tdewolff/canvas: https://github.com/tdewolff/canvas (`svg.go`, `go.mod`, `go.sum`)
- kanrichan/resvg-go: https://github.com/kanrichan/resvg-go (`internal/Cargo.toml`, `LICENSE`)
- xo/resvg: https://github.com/xo/resvg
- ajstarks/svgo: https://github.com/ajstarks/svgo
- go-text/typesetting: https://github.com/go-text/typesetting
- Blue-Mink/gosvg: https://github.com/Blue-Mink/gosvg (README, `CAIROSVG_IOU.md`, `text.go`)
- iamshiqing/svgoimg: https://github.com/iamshiqing/svgoimg
- jilieryuyi/go-svg: https://github.com/jilieryuyi/go-svg
- excitoon/coolsvg-go: https://github.com/excitoon/coolsvg-go
- gogpu/gg: https://pkg.go.dev/github.com/gogpu/gg
- pgavlin/svg2: https://pkg.go.dev/github.com/pgavlin/svg2
- golang.org/x/image (`font/sfnt/sfnt.go` `Font.Kern`, `vector/`): https://cs.opensource.google/go/x/image
- mraerino/atem-go: https://github.com/mraerino/atem-go
- joshxtra/atem-go: https://pkg.go.dev/github.com/joshxtra/atem-go
- HeyJ0e/atem-connection-go: https://github.com/HeyJ0e/atem-connection-go
- bdogan/go-atem: https://github.com/bdogan/go-atem
- atem-connection: https://github.com/Sofie-Automation/sofie-atem-connection
- Companion ATEM module: https://github.com/bitfocus/companion-module-bmd-atem (`package.json`)
- LibAtem: https://github.com/LibAtem/LibAtem
- PyATEM: https://pypi.org/project/pyatem/
- SKAARHOJ protocol notes: https://www.skaarhoj.com/fileadmin/BMDPROTOCOL.html
- Stream Deck libraries: links in the table in §3.1; rafaelmartins/usbhid https://github.com/rafaelmartins/usbhid; buglloc/usbhid https://github.com/buglloc/usbhid
