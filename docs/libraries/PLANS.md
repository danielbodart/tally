# Plans for three Go libraries

This document records the possible plans for three Go libraries that the
tally Go port can grow into: an SVG renderer, a Blackmagic ATEM client and
an Elgato Stream Deck driver. It is a plan, not a commitment.

The evidence is in two research reports in this folder:

- `research-2026-12.md`: the gap research for all three areas, with sources.
- `research-streamdeck-2026-12.md`: the in-depth review of the Go Stream
  Deck libraries against the Elgato HID specification.

## Decisions so far (December 2026)

| Area | Decision |
|---|---|
| Stream Deck | A public package of tally (`driver/streamdeck`). It gets its own `go.mod` only when someone needs it without tally's dependencies. |
| ATEM | A public package of tally (`driver/atem`). Extract it later if it grows. |
| SVG | No SVG library in the port. tally draws its faces directly with a small internal renderer. The full SVG library is a separate project after the port. |
| Dependencies | The Go standard library, plus `golang.org/x/image` and `github.com/go-text/typesetting` for fonts and text. Each library must keep to this. |

## Rules for all three libraries

These rules keep the code ready to become a public library, and keep the
binaries of its users small.

1. Depend on the standard library only, with the exceptions above. Check
   `go mod graph` at each change of `go.mod`.
2. Keep no package-level state. All state belongs to a value that the caller
   makes.
3. Do no heavy work in `init` functions, and fill no large tables at start.
   The Go linker keeps all code that `init` reaches, also in programs that
   do not use it.
4. Do not use reflection. A call such as `reflect.Value.MethodByName` with a
   name that is not a constant stops the linker from removing unused methods.
5. Keep the API small. Add features only when a user needs them.
6. Test without hardware: golden packets, fakes and recorded data. Add one
   hardware test with each new device.

The Go linker removes functions that nothing reaches. This is called dead
code elimination (the `deadcode` pass of `cmd/link`). Thus a large library
costs little in a binary that uses a small part of it, if the library keeps
to rules 3 and 4.

## 1. SVG renderer

### Need

The gap is real and large. No Go renderer reaches the quality of resvg.
Several small renderers appeared in 2026, but:

- None has good text. Only two render `<text>`, without full shaping.
- None publishes results against the resvg test suite.
- Most have one author, and some look machine-written in a few days.

This is the only one of the three areas with wide demand: thumbnail
services, chart and report servers, GUI toolkits and PDF tools.

### What makes it possible

- Text shaping is solved in Go. `go-text/typesetting` is a port of HarfBuzz,
  used by Gio and Fyne. It needs only `golang.org/x/image` at run time.
- `golang.org/x/image/vector` gives exact anti-aliased coverage. It has no
  stroker and only the non-zero fill rule.
- The resvg licence is MIT or Apache-2.0, and so is its test suite. A port
  of its design, and a copy of its tests, is allowed. Keep the copyright
  notice.
- The resvg test suite has 1,861 tests. Each test is a 200×200 SVG with a
  reference PNG. This gives a measurable target that no Go renderer has.

| Test area | Tests |
|---|---|
| Text | 425 |
| Filters | 419 |
| Painting | 326 |
| Structure | 273 |
| Paint servers | 173 |
| Shapes | 133 |
| Masking | 112 |

### Design

Follow the three stages of usvg and resvg. Port the design and the
behaviour, not the Rust code line by line.

1. **Parse and resolve.** Read XML and CSS, resolve inheritance, units,
   `use`, paint servers and text layout. The result is a small tree of
   groups, paths and images. Text becomes paths here.
2. **Render.** Walk the tree. Rasterise the paths, and composite the groups
   with their clips, masks and filters.
3. **Raster primitives.** Path geometry, flattening, stroking, dashing,
   anti-aliased fill, gradients and patterns.

### Size

| Part | Lines of Go | Difficulty |
|---|---|---|
| XML parsing (with `encoding/xml`) | 300 | Low |
| CSS subset | 1,500 | Medium |
| Attribute types: colours, lengths, transforms, path data | 3,000 | Low, many edge cases |
| Tree resolution | 6,000 | Medium |
| Path geometry and flattening | 2,000 | Medium |
| Stroker and dasher | 2,000 | High |
| Rasteriser (wrap `x/image/vector`, or own) | 500 to 1,500 | Medium |
| Paint: gradients and patterns | 1,500 | Medium |
| Compositing, opacity, clip paths, masks | 1,500 | Medium |
| Images: PNG, JPEG, GIF, nested SVG | 800 | Low |
| Filters: 17 primitives | 5,000 | High |
| Text layout | 5,000 | Very high |
| resvg test-suite harness | 500 | Low |
| **Total** | **about 30,000** (25,000 to 40,000) | |

Without `go-text/typesetting`, add an own OpenType parser and shaper: 30,000
to 50,000 more lines. This is not recommended.

The hardest parts, in order:

1. SVG text layout: positions per character, `textPath`, anchors over many
   spans, baselines, bidirectional text and font fallback.
2. Filters: many primitives, colour spaces and exact region rules.
3. A strong stroker: joins on tight curves, zero-length segments, dashes.
4. Pixel parity: compare with a tolerance, because anti-aliasing rounding
   differs from resvg's rasteriser.

### Staged plan

| Stage | Content | Measure |
|---|---|---|
| 0 | The tally renderer in the port: rects, circles, paths with arcs, round strokes, transforms, one rounded clip, images with cover crop, text with letter spacing. About 2,000 to 3,000 lines. | tally golden files |
| 1 | Library skeleton: parse, tree, raster and render packages, plus the test-suite harness. | A pass rate from the first day, also if it is low |
| 2 | Shapes, structure, painting, paint servers and masking: about 1,000 tests. Useful for icons and charts. | 90% in these areas |
| 3 | Text: 425 tests. | Pass rate for text |
| 4 | Filters: 419 tests. | Pass rate for filters |
| 5 | Version 1.0: pass rates per area in the README, parser fuzzing, resource limits, no external fetches by default. | |

Do not block the tally port on this library. Start it after the port, from
the tally renderer.

## 2. Blackmagic ATEM client

### Need

The gap is real and medium in size, but the audience is small.

- The Go clients are small, old, transport-only, or bring many dependencies.
  For example, `mraerino/atem-go` stopped in 2023 and pulls in 111 modules.
- `HeyJ0e/atem-connection-go` (Apache-2.0, standard library only) has only
  the transport layer. Its design is a good reference for the session code.
- The reference is `atem-connection` (TypeScript, MIT): about 15,000 lines,
  225 commands, and recorded state dumps from real switchers. These dumps
  can be test fixtures for a Go library. Keep the MIT notice.
- Do not port code from LibAtem (C#) or PyATEM. Their licence is LGPL-3.0.

Possible users: Go broadcast and church or school AV tools, tally light
systems, hardware panel makers, and single-binary bridges from MQTT, HTTP or
MIDI to an ATEM.

### Scope levels

| Level | Content | Lines of Go |
|---|---|---|
| tally (now) | UDP session: handshake, ordered acknowledgements, resend, keepalive, restart after silence, reconnect. A command registry and a state tree. Fade to Black: the toggle command and the state. | 600 to 1,000 |
| Focused library | Add: switcher (program, preview, cut, auto), transitions, downstream and upstream keyers on air, aux outputs, run macros, audio levels, recording and streaming status of the Mini Pro and Extreme. | 6,000 to 10,000 |
| Full library | Add: all keyer types, SuperSource, media players and media pool, macro recording, the classic and Fairlight audio mixers, multiviewer, camera control, timecode, and the data transfer of stills, clips, audio and labels. | 20,000 to 30,000 |

### Design for growth

- A command registry: each 4-character command name maps to a decoder and
  an encoder.
- A typed state tree, with change paths, so that a user interface can see
  what changed.
- Tests against captured packets and the recorded dumps from
  `atem-connection`.

### Staged plan

1. Internal package in the tally port (Fade to Black).
2. If the port works well, extract it to its own repo.
3. Add command families when a user needs them. Start with recording and
   streaming on the Mini Pro, because that device is available for tests.
4. Build the full library only if real users appear.

## 3. Elgato Stream Deck driver

### Need

The gap is small. Two Go libraries work without cgo:

- `rafaelmartins.com/p/streamdeck` (BSD-3): Mini, MK.2, Plus and Neo.
- `NJannasch/streamdeck-go` (MIT): claims 17 models, but has three commits
  from one day and only one model tested on hardware.

The others need cgo through hidapi or libusb, which breaks a static build.

The in-depth review found defects that matter for tally:

- NJannasch drops events when its channel is full. A lost key release breaks
  long press.
- rafaelmartins runs each handler in a new goroutine, so events can arrive
  out of order. Its image writes have no lock.
- No library lets the caller send a finished JPEG to a region of the strip.
- The standard `image/jpeg` writes only 4:2:0 colour. That blurs saturated
  colours such as the red muted key. The driver must accept finished JPEG
  bytes, so that the caller can use a 4:4:4 encoder.

### Scope levels

| Level | Content | Lines of Go |
|---|---|---|
| tally (now) | Stream Deck + only: own hidraw access, enumeration, one ordered event channel without lost events, key and strip images as finished JPEG bytes, brightness, unplug handling. | 600 to 900, plus about 300 for hidraw |
| All models | Add the other models as table entries: key count, image size, format, rotation and report layout. | 2,000 to 3,000 |
| Windows | `hid.dll` and `setupapi.dll` through `syscall`, with overlapped writes. | about 500 |
| macOS | IOKit. This needs a foreign function library (for example purego), which breaks the dependency rule. Decide later. | |

### API sketch (from the review)

- `List` and `Open` by vendor and product ID, `Close`, `Err`.
- One ordered event channel without lost events, with timestamps: key
  down and up, dial down and up, dial turn, tap, long tap and swipe on the
  strip.
- `SetKeyJPEG(index, bytes)` and `SetStripJPEG(rect, bytes)`, each write under
  a lock.
- `FillKey`, `FillStrip`, `SetBrightness`, `ShowLogo`, `SetSleep`, `Firmware`.
- A `Transport` interface, so that the hidraw code, a Windows transport and
  a test fake can replace each other.

Two facts from the hardware specification:

- The strip reports a gesture only after the finger lifts. Feedback while a
  finger is on the strip is not possible.
- The firmware sets the threshold for a long tap on the strip.

### Staged plan

1. Internal package in the tally port, Stream Deck + only.
2. If the port works well, extract it to its own repo.
3. Add the Windows transport, for the Windows version of tally.
4. Add other models only when a device is available for a hardware test.

## Order

| Order | Work | When |
|---|---|---|
| 1 | Stream Deck internal package | In the port |
| 2 | ATEM internal package | In the port |
| 3 | tally renderer (SVG stage 0) | In the port |
| 4 | Extract the Stream Deck driver | After the port works well |
| 5 | SVG library, stages 1 to 5 | After the port |
| 6 | Extract and grow the ATEM client | Optional, after the port |
