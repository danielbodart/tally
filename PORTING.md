# Porting tally to Go

This file is for the people and agents that port tally from TypeScript to Go.
It gives the package map, the contracts, the owner of each package, and the parity rule.
The TS stays the reference until the cutover. Then this file goes.

## Rules

These are Dan's decisions. They override the design documents.

1. Parity only. Do not add long press, double press, long tap, swipe or new config fields.
   A strip tap is the dial press, as in the TS.
   The input events keep down, up and a time, so gestures can come later.
2. Rendering is pure Go: `golang.org/x/image` and `github.com/go-text/typesetting`.
   No wasm, no resvg, no Rust, no cgo.
3. `internal/streamdeck` and `internal/atem` use the standard library only.
   Write them so that they can become libraries: no package state, no `init` work, no reflection, a small API, own tests.
4. Commands have no timeout, as today.
5. Allowed third-party modules: `golang.org/x/image`, `github.com/go-text/typesetting`, `github.com/godbus/dbus/v5`, `github.com/jfreymuth/pulse`.
   Nothing else. See "Third-party modules" for an open problem.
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
| `mise exec -- ./run go-check` | `gofmt`, `go vet` of `./internal/... .`, and `go vet` for Windows of every package except `cli` and `platform`. |
| `mise exec -- ./run go-test [flags]` | `go test -race -count=1 ./internal/... .`. |
| `mise exec -- ./run golden` | Records `testdata/golden` again from the TS. Do not run it unless Dan asks. |
| `mise exec -- ./run check` and `./run test` | The TS checks and tests. They must stay green. |

The race detector needs cgo, so a C compiler.
NixOS has none on the PATH, so `go-test` runs the tests in `nix shell nixpkgs#gcc`.
Do not run `go ... ./...` from the repo root: it walks into `node_modules`.

Tests must not sleep for time. Use `clock.Fake`.

## Package map

U0 made every package. Packages that belong to a later unit are stubs: their functions panic with "not implemented yet (unit Un)".
Keep the exported names and signatures. A change to a contract needs a note to every open unit.

| Package | Owner | What it is |
|---|---|---|
| `main.go` | U6 | Calls `cli.Main`. `-ldflags "-X main.version=..."` sets the version. |
| `internal/fonts` | U0 (done) | The three Barlow Condensed TTFs and OFL, embedded. `TTF(weight)`. |
| `internal/theme` | U0 (done) | Tones, icons, KEY, LCD and NOW tokens. The name order is the order of the error messages. |
| `internal/jsfmt` | U0 (done) | JS `String(number)`, `Math.round`, `n()`, `Number(string)`, `toUpperCase`, `trim`. Passes `vectors/jsfmt.json` and `vectors/upper.json`. |
| `internal/clock` | U0 (done) | `Clock`, `Timer`, `Real()`, `Fake` (`Advance` fires timers in time order). |
| `internal/view` | U0 (done) | Plain data from the engine to the renderer: `Key`, `Face`, `Panel` and the panel kinds. Comparable with `==`. |
| `internal/input` | U0 (done) | Input events: `KeyDown`, `KeyUp`, `DialDown`, `DialUp`, `DialTurn`, `StripTap`, `Lost`, each with a time. |
| `internal/provider` | U0 (done) | Interfaces: `Runner`, `Follower`, `AudioEvents`, `Media`, `Fade`; `Result`, `MediaTrack`, `FadeState`; `Show(argv)`. |
| `internal/golden` | U0 (done) | Test helper: reads `testdata/golden`; `ComparePixels` is the parity rule. |
| `internal/streamdeck` | U1 (done) | Stream Deck + over hidraw. `New(Transport, Info)`, `List`, `Open`, the `Deck` methods, `Event`, `Parser`, `ModelByUSB`. `List` also gives other Elgato models (`Model.ID`, `Model.Supported`), for the "found <models>" log. `Clear` is the TS `clearPanel`. |
| `internal/atem` | U2 | ATEM session layer and the fade to black commands. `Dial`, `Client`, `FadeAuto`, `ParseFadeState`. |
| `internal/render` | U3 | View to SVG, byte for byte as the TS. `Measurer`, `Rasterizer`, `Renderer`, `FitLabel`, `Ellipsize`. |
| `internal/render/textwidth` | U3 | The opentype.js width, in pure Go. |
| `internal/render/raster` | U3 | Pure Go rasteriser of the SVG that `render` writes. |
| `internal/jpeg444` | U3 | 4:4:4 baseline JPEG at quality 100. |
| `internal/config` | U4 | Ordered JSON reader, types, checks, `Error`. Types are fixed now; `Load`, `Parse`, `CheckKeyArea` are stubs. |
| `internal/status` | U4 | `SelectFace`, `ParseLevel`, `ParseBalance`, `ParseTrack`, `SiteName`, `MediaLine`, `MediaFace`, `AtemFace`. |
| `internal/triggers` | U4 | `Hub`: audio, player, interval, follow; 50 ms debounce; shared sources. |
| `internal/engine` | U4 | The loop, the controls, `Serial`, the tick coalescer, warn, the reporter. `Surface`, `ArtCache`, `Deps`. |
| `internal/provider/command` | U5 | `os/exec` `Runner` and `Follower`. |
| `internal/provider/pulse` | U5 | `AudioEvents` with `jfreymuth/pulse` (Linux only). |
| `internal/provider/mpris` | U5 | `Media` with `godbus/dbus/v5` (Linux only). |
| `internal/provider/atem` | U5 | `Fade` over `internal/atem`. |
| `internal/art` | U5 | Cover cache: memory 16, disk 200, fetch limits. |
| `internal/surface` | U5 | The deck adapter: discovery, cache, render, encode, send, events. |
| `internal/platform` | U6 | `platform_linux.go`: the providers of Linux. The only package that knows them. |
| `internal/cli` | U6 | Arguments, USAGE, the daemon, `check`, `render`, `calibrate`. |

U6 also owns the final `./run`, `mise.toml`, CI, `flake.nix`, `nix/` and the cutover.

### Dependency rules

- `view`, `input`, `theme`, `jsfmt`, `clock`, `config`, `status`, `engine`, `triggers`, `render` and its children, and `jpeg444` use no system integration: no `os/exec`, no D-Bus, no HID, no network.
- `engine` does not import `render`. It sends views.
- Only `surface` imports `streamdeck`. Only `provider/atem` imports `atem`.
- Only `platform` and `cli` know the concrete providers.
- Only `render/textwidth` and `render/raster` import `x/image` or `go-text`.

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

`go.mod` has no `require` yet, because no code imports a module yet.
The unit that first imports a module adds it.

**Open problem, for Dan.** I checked the four allowed modules with `go mod graph` and `go list -deps` (Go 1.27.5, 27 December 2026).
Two of them bring in other modules:

| Module (version) | Its requirements | Linked into the binary |
|---|---|---|
| `github.com/jfreymuth/pulse` v0.1.3 | none | - |
| `github.com/godbus/dbus/v5` v5.2.4 | `golang.org/x/sys` | Nothing on linux, windows or darwin. In the graph only. |
| `github.com/godbus/dbus/v5` v5.1.0 | none | - |
| `golang.org/x/image` v0.49.0 | `golang.org/x/sys`, `golang.org/x/text` | `x/sys/cpu` (from `vector`) and `x/text/encoding/charmap` with 4 more `x/text` packages (from `font/sfnt`). |
| `golang.org/x/image` v0.23.0 | `golang.org/x/text` | `x/text` as above. Every version of `x/image` requires `x/text`. |
| `github.com/go-text/typesetting` v0.3.5 | `golang.org/x/image`, `github.com/go-text/typesetting-utils` | `x/image` packages (`math/fixed`, `tiff`, `ccitt`). `typesetting-utils` is test data: in the graph only. |

The graph of `x/text` v0.45.0 also names `x/tools`, `x/mod` and `x/sync`. None of them is linked.

So `x/image` and `go-text/typesetting` cannot come in without `golang.org/x/text` and `golang.org/x/sys`.
Both are from the Go team, as `x/image` is. The rule says to stop and ask, so U3 must wait for Dan's answer before it adds them.
Possible answers:

1. Allow `golang.org/x/text` and `golang.org/x/sys` too (the smallest change).
2. Use `go-text/typesetting` to read fonts and shape, and do not use `x/image/font/sfnt`. `x/image` still comes in through `go-text`, so `x/text` stays in the graph. Only the linked set gets smaller.
3. Use neither: own font reader and own rasteriser. Much more work.

For godbus: pin v5.1.0 (no requirements), or allow v5.2.4 with `x/sys` in the graph only.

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
- CI is not changed yet.
- `go.mod` has no requirements yet (see "Third-party modules").
