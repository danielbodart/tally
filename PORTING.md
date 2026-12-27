# Porting tally to Go

This file is for the people and agents that port tally from TypeScript to Go.
It gives the package map, the contracts, the owner of each package, and the parity rule.
The TS stays the reference until the cutover. Then this file goes.

## Rules

These are Dan's decisions. They override the design documents.

1. Parity only. Do not add long press, double press, long tap, swipe or new config fields.
   A strip tap is the dial press, as in the TS.
   The input events keep down, up and a time, so gestures can come later.
2. Rendering is pure Go with the standard library only: own font, shaping and raster code (`render/sfnt`, `render/raster`).
   Do not use `golang.org/x/image` or `github.com/go-text/typesetting`: they bring in `golang.org/x/text` and `golang.org/x/sys`.
   No wasm, no resvg, no Rust, no cgo.
3. `internal/streamdeck` and `internal/atem` use the standard library only.
   Write them so that they can become libraries: no package state, no `init` work, no reflection, a small API, own tests.
4. Commands have no timeout, as today.
5. Allowed third-party modules: `github.com/godbus/dbus/v5`, `github.com/jfreymuth/pulse`.
   Nothing else. See "Third-party modules".
6. The config schema, its messages, its check order, the CLI and the home-manager module stay compatible.
   nix-config only moves its pin.
7. Native PulseAudio events and MPRIS over D-Bus. Key and dial actions still run the configured commands.
   Providers are behind interfaces, with one wiring file per system.
   There is no Windows code, but the pure packages must build for `GOOS=windows`.

## Work

- Do all work in a local worktree of `~/Projects/tally`. Do not push. Do not change `trunk`.
- The integration branch is `go-port`, in `/home/dan/Projects/tally-wt/go-port`.
- Run `git pull --rebase` before you start, if the branch has an upstream.
- End each commit message with `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>`.
- Do not stop the tally service. Do not open the deck. Do not talk to the ATEM.
  Do not run commands that change audio, volume, the camera or the ATEM.
  Hardware tests come later, with Dan.
- Write comments and docs in Simplified Technical English, as the TS source does.

## Commands

Go comes from mise. Run every command through it.

| Command | What it does |
|---|---|
| `mise exec -- ./run go-check` | `gofmt`, `go vet` of `./internal/... .`, `go vet` for Windows of every package except `cli` and `platform`, and a check that only the allowed modules link. |
| `mise exec -- ./run go-test [flags]` | `go test -race -count=1 ./internal/... .`. |
| `mise exec -- ./run check` and `./run test` | `go-check` or `go-test`, then the TS checks or tests. They must stay green. |
| `mise exec -- ./run parity [DIR] [-strict]` | G5: `scripts/parity.sh` draws both configs, with and without `--faces`, with the TS and with Go, and compares them with `internal/golden/pixeldiff`. |
| `mise exec -- ./run build` and `./run release` | The static Go binary (`CGO_ENABLED=0`, `-trimpath`, `-s -w`, version by `-X main.version`). |
| `mise exec -- ./run ts-build` | The Bun binary of the TS, for a comparison on the deck until the cutover. |
| `mise exec -- ./run golden` | Records `testdata/golden` again from the TS. Do not run it unless Dan asks. |

The race detector needs cgo, so a C compiler.
NixOS has none on the PATH, so `go-test` runs the tests in `nix shell nixpkgs#gcc`.
Do not run `go ... ./...` from the repo root: it walks into `node_modules`.

Tests must not sleep for time. Use `clock.Fake`.

## Package map

U0 made every package. Packages that belong to a later unit are stubs: their functions panic with "not implemented yet (unit Un)".
Keep the exported names and signatures. A change to a contract needs a note to every open unit.

| Package | Owner | What it is |
|---|---|---|
| `main.go` | U6 (done) | Calls `cli.Main`. `-ldflags "-X main.version=..."` sets the version. |
| `internal/fonts` | U0 (done) | The three Barlow Condensed TTFs and OFL, embedded. `TTF(weight)`. |
| `internal/theme` | U0 (done) | Tones, icons, KEY, LCD and NOW tokens. The name order is the order of the error messages. |
| `internal/jsfmt` | U0 (done) | JS `String(number)`, `Math.round`, `n()`, `Number(string)`, `toUpperCase`, `trim`, `IsSpace` (JS white space and `\s`), `DecodeText` (the WHATWG UTF-8 decoder of `file.text()` and `Response.text()`). Passes `vectors/jsfmt.json` and `vectors/upper.json`. |
| `internal/clock` | U0 (done) | `Clock`, `Timer`, `Real()`, `Fake` (`Advance` fires timers in time order). `Sleep(ctx, clk, d)`. `Every(clk, period, f)` gives a `*Ticker` with `Stop`, as `setInterval`. |
| `internal/retry` | (done) | `Backoff` (1 s, doubling to 30 s; a run of more than 30 s resets it) and `Loop(ctx, clk, run)`: the restart loop of the providers. Each provider gives only the body of one run and its log lines. |
| `internal/view` | U0 (done) | Plain data from the engine to the renderer: `Key`, `Face`, `Panel` and the panel kinds. Comparable with `==`. |
| `internal/input` | U0 (done) | Input events: `KeyDown`, `KeyUp`, `DialDown`, `DialUp`, `DialTurn`, `StripTap`, `Lost`, each with a time. |
| `internal/provider` | U0 (done) | Interfaces: `Runner`, `Follower`, `AudioEvents`, `Media`, `Fade`; `Result`, `MediaTrack`, `FadeState`; `Show(argv)`. |
| `internal/golden` | U0 (done) | Test helper: reads `testdata/golden`; `ComparePixels` is the parity rule; `Diff.Residual` is the known residual (below); `ReadPNG`. `golden/pixeldiff` is the G5 command of `scripts/parity.sh`. |
| `internal/streamdeck` | U1 (done) | Stream Deck + over hidraw. `New(Transport, Info)`, `List`, `Open`, the `Deck` methods, `Event`, `Parser`, `ModelByUSB`, `Plus()`. `List` also gives other Elgato models (`Model.ID`, `Model.Supported`), for the "found <models>" log. `Supported` compares the USB vendor and product ID. `New` checks the model and closes the transport if it is not supported. `Clear` is the TS `clearPanel`. |
| `internal/atem` | U2 | ATEM session layer and the fade to black commands. `Dial`, `Client`, `FadeAuto`, `ParseFadeState`. |
| `internal/render` | U3 | View to SVG, byte for byte as the TS. `Measurer`, `Rasterizer`, `Renderer`, `FitLabel`, `Ellipsize`. |
| `internal/render/sfnt` | U3 | TrueType reader and shaper, standard library only. Tables: `head`, `hhea`, `hmtx`, `maxp`, `cmap` (format 4 and 12), `loca` and `glyf` (simple and composite glyphs), `GSUB` and `GPOS` (with extension lookups). Features: GSUB `liga` (lookup type 4) and GPOS `kern` (lookup type 2, pair format 1 and 2). `Shape` applies them as rustybuzz does, for resvg. The kern subtables read as opentype.js reads them, for the widths. Only for the embedded, trusted fonts. |
| `internal/render/textwidth` | U3 | The opentype.js width, in pure Go, over `sfnt`. |
| `internal/render/raster` | U3 | Pure Go rasteriser of the SVG that `render` writes, over `sfnt`. |
| `internal/jpeg444` | U3 | 4:4:4 baseline JPEG at quality 100. |
| `internal/config` | U4 | Ordered JSON reader, types, checks, `Error`. Types are fixed now; `Load`, `Parse`, `CheckKeyArea` are stubs. |
| `internal/status` | U4 | `SelectFace`, `ParseLevel`, `ParseBalance`, `ParseTrack`, `SiteName`, `MediaLine`, `MediaFace`, `AtemBase`, `AtemFace`, `PanelView` (the panel view of the engine and of `render`). |
| `internal/triggers` | U4 | `Hub`: audio, player, interval, follow; 50 ms debounce; shared sources. |
| `internal/engine` | U4 | The loop, the controls, `Serial`, the tick coalescer, warn, the reporter. `Surface`, `ArtCache`, `Deps`. |
| `internal/provider/command` | U5 (done) | `os/exec` `Runner` and `Follower` (field `Clock` for tests). No timeout. A signal gives 128 + the signal, as Bun did. `ChildEnv` drops `TALLY_LIBRARY_PATH`. Output decodes with `jsfmt.DecodeText`, as `Response.text()`. |
| `internal/provider/pulse` | U5 (done) | `AudioEvents` with `jfreymuth/pulse` `proto` (Linux only): sink, source, server and card events; one value at each connect; backoff 1 s to 30 s. The cookie: `$PULSE_COOKIE`, else `$XDG_CONFIG_HOME/pulse/cookie`, `~/.config/pulse/cookie`, `~/.pulse-cookie`, else 256 zero bytes. Live test: `-tags live`. |
| `internal/provider/mpris` | U5 (done) | `Media` with `godbus/dbus/v5` (Linux only). Use `&mpris.Media{Log: ...}`; `Close` ends the connection of `Now`. Follows playerctl 2.4 rules (`CanPlay`, empty metadata, position), checked against recorded playerctl output. Live test: `-tags live`. |
| `internal/provider/atem` | U5 (done) | `Fade` over `internal/atem`: `New(host, log)`. |
| `internal/art` | U5 (done) | Cover cache: memory 16, disk 200, fetch limits. `New(dir, log, opts...)`: no `post` argument, because the engine posts `done` itself. |
| `internal/surface` | U5 (done) | The deck adapter: discovery, cache, render, encode, send, events. `surface.HID{}` is the `Opener` over `streamdeck`. `Deck` has `Clear`. `New(..., opts...)` with `WithClock`. The caller cuts the brightness to an int. The slot counts are `config.KeyCount` and `config.DialCount`. `Map` and the strip writes use `theme.LCD.Segment`. |
| `internal/platform` | U6 (done) | `platform_linux.go`: the providers of Linux. The only package that knows them. `Set.Close` ends the MPRIS connection. |
| `internal/cli` | U6 (done) | Arguments, USAGE, the daemon, `check`, `render` (the files of `renderAll`), `calibrate`. Output and exit codes as the TS. Tests: the command lines, G5 against `render-files.json` and the golden SVGs and pixels, calibrate on a fake deck, the daemon stop. |

U6 also owns the final `./run`, `mise.toml`, CI, `flake.nix`, `nix/` and the cutover.

### Dependency rules

- `view`, `input`, `theme`, `jsfmt`, `clock`, `config`, `status`, `engine`, `triggers`, `render` and its children, and `jpeg444` use no system integration: no `os/exec`, no D-Bus, no HID, no network.
- `engine` does not import `render`. It sends views.
- Only `surface` imports `streamdeck`. Only `provider/atem` imports `atem`.
- Only `platform` and `cli` know the concrete providers.
- No package imports `x/image` or `go-text` (rule 2). Only `render/textwidth` and `render/raster` import `render/sfnt`.
- Providers do not import `triggers`. The restart loop is in `retry`.

### Concurrency rules

1. One engine loop goroutine owns all control state and runs the trigger callbacks.
2. The engine inbox is an unbounded queue. A post never blocks.
3. `Surface.DrawKey` and `DrawPanel` never block. They keep the newest view per slot and signal the sender. The newest wins.
4. A command runs in its own goroutine and posts its `Result` to the inbox.
5. Timers come from `clock.Clock`. A timer posts to the inbox.
6. The streamdeck read loop may block on its `Events` channel. The surface reads it and posts to the engine, which never blocks. So the chain cannot deadlock.

### Input

The surface maps deck events to `input.Event`:

- key down and up: `KeyDown`, `KeyUp` with the key index.
- dial down and up: `DialDown`, `DialUp`. Dial turn: `DialTurn` with the signed ticks.
- strip tap: `StripTap` with segment `x / 200`, only for 0..3.
- long tap and swipe: dropped, as in the TS.
- a lost deck: `Lost`.

The engine acts on `KeyDown`, `DialDown`, `DialTurn` and `StripTap` (as `DialDown` of that dial), as the TS does. It ignores the rest.

## Third-party modules

`go.mod` requires `github.com/godbus/dbus/v5` v5.1.0 and `github.com/jfreymuth/pulse` v0.1.3 (U5).
`go mod graph` shows no other module. Pin godbus at v5.1.0: v5.2.x requires `golang.org/x/sys`.

The render packages use the standard library only (rule 2). Dan chose this over `golang.org/x/image` and `github.com/go-text/typesetting`.
Both of those modules require `golang.org/x/text` and `golang.org/x/sys`.

Commands to check again:

```sh
mise exec -- go mod graph
mise exec -- go list -deps ./internal/... . | grep '\.'   # third-party packages that link
GOOS=windows mise exec -- go list -deps . | grep '\.'
```

## Parity

`testdata/golden` is the oracle. `scripts/golden.ts` recorded it from the TS once (commit in its README).
Go never writes it. Only Dan may ask for a new recording.

| Gate | Test | Pass rule |
|---|---|---|
| G1 SVG | `render` on the views of each case, with a replay `Measurer` from `widths.json.gz` (an unknown call fails), then with `textwidth` | SVG bytes equal `svg/<case>.svg` |
| G2 Width | `textwidth` against every entry of `widths.json.gz` | float64 bits equal. Each other result needs Dan's approval, with the list. It must still give equal SVG in G1. |
| G3 Pixels | `raster` on each golden SVG, at each scale in `cases.json` | `golden.ComparePixels(...).Pass()` (below) for every case |
| G4 JPEG | `jpeg444` on each scale-1 PNG that has a JPEG | SOF0 sampling factors `0x11` for all three components; Go-decoded pixels within 3 per channel of the Go-decoded `jpeg/<case>.jpg` |
| G5 End to end | U6: TS `bun src/main.ts render` and Go `tally render` on both configs, with and without `--faces` | Same file list (`render-files.json`); each PNG passes G3 |
| G6 Behaviour | Config cases, vectors, ported TS tests | Messages and values equal |
| G7 Hardware | Dan's checklist and a photo next to the TS build | Dan says yes |

### Parity metric (G3)

Two rasterisers give a little different anti-aliasing on the same shapes. So the rule is strict on flat areas and loose on edges.
A pixel is flat when its 3 x 3 neighbourhood in the TS image has one colour. All other pixels are edge pixels.
The images are straight RGBA. The difference is per channel, 0..255.

| Measure | Limit |
|---|---|
| Size | equal |
| Largest difference on a flat pixel | 2 |
| Largest difference on an edge pixel | 96 |
| Share of edge pixels with a difference of 32 or less | at least 99.5 % |
| Mean difference over all pixels and channels | 1.0 or less |

A 1 px shift of an edge, a wrong colour on a flat area, or a wrong size fails.
Anti-aliasing noise passes. `internal/golden/pixels_test.go` shows both.
Print `Diff.String()` for each case in the test log, so Dan can see the numbers.
Dan also checks the result by eye: U3 writes side-by-side PNGs of the TS and Go pixels for him.
A change to a limit needs Dan's approval.

Known residual: the stroker of `render/raster` is not Skia's. So some faces with curved stroked icons (the headset, the fade-to-black circle) and `deck.png` miss the strict rule: a flat pixel next to a stroke differs by up to 32, or the edge share is 0.994. `golden.Diff.Residual` is the limit for these cases. The tests and `pixeldiff` list each such case and fail only on a case that is worse. `pixeldiff -strict` fails on them too.

### Config and messages (G6)

- `config/cases.json.gz`: each case has JSON text, and either `error` (the exact message) or `parsed` (the TS config as `JSON.stringify` wrote it: absent fields are left out).
- `config/load-errors.json`: the reason text comes from Bun. Go keeps `<path>: cannot read: ` and `<path>: not JSON: ` and gives its own reason.
- A state named `__proto__` is lost in the TS (a bug). Go keeps it. This is the only planned difference.

## Deviations from the recommended design

- No `gesture` package and no new config fields (rule 1). `input.Event` replaces `gesture.Raw`.
- No wasm, no resvg shim, no Rust: `render/raster` is pure Go (rule 2). The G3 rule is the metric above, not "RGBA equal".
- `streamdeck` and `atem` are internal packages, not repos (rule 3). The ATEM fade commands are in `atem`, not in a sub-package `ftb`.
- New package `theme`: the tokens and icons that both `config` and `render` need.
- New package `golden`: one reader of the goldens and one pixel rule for every unit.
- View optional values use `Has...` flags instead of pointers, so views compare with `==`.
- CI (U6): the test job runs `./run check`, `./run test` (Go and TS) and `./run parity`. The build job makes the static Go binaries with the same asset names. The flake installs the static binary with no wrapper and no library path. The nix and release jobs did not change. CI runs only on trunk, so the branch has not run it.
- A drawing error on the deck (rasterise or JPEG encode) logs "cannot draw <slot>: <reason>" and keeps the deck; the slot keeps its old image. The TS called `lost()` and opened the deck again. A bad image is not a lost deck, so Go keeps it. A write error still loses the deck, as in the TS.
- `./run render` uses Go. `./run ts-build` keeps the Bun binary buildable until the cutover.
- The home-manager module keeps all options. Only the text of `path` changed: tally itself needs no tool on the PATH now; the defaults stay for the commands of the config.
