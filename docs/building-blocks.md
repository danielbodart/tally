# tally as building blocks

This document gives the shape of tally: a set of building blocks with clean contracts between them.
It is the preparation for two new uses: the AV deck on a Raspberry Pi (`av-control.md`) and tally on Windows.

## Status

The v2 refactor is done: steps 0 to 10 of its build sequence. The contracts, the modules, the wiring and the public packages exist.
What remains is Windows. The `denon`, `cec` and `ir` modules are built: see `modules/denon.md`, `modules/cec.md` and `modules/ir.md`. See "Order of work".
The rules of `architecture.md` and the library rules of `libraries/PLANS.md` apply.

## Aim

tally is not a product that tries to do everything, as Bitfocus Companion or the Elgato app do.
It is source code that a person owns and changes, often with a coding agent.

- A user takes the full source. They keep the blocks they need and change or remove the rest.
- A user can also fork the whole project and rewrite it.
- So the important thing is clean interfaces and contracts between the parts, not a plugin system or a large config language.

The test of a clean contract is the **delete test**: to remove a feature, a user deletes its package and one line of wiring. Nothing else breaks.

## Decisions

1. **Two levels of API.**
   - The **library level** is the public packages. A user writes their own `main.go`, with their own wiring, modules and look.
   - The **config level** is the `tally` binary. It is one app built from the library only, with all the standard modules. The JSON config chooses which modules start and binds the keys.
   - The config level has no special access. To go from the easy level to the advanced level, a user copies its `main.go`.
2. **One binary for each OS and architecture.** Today the stripped binary is 9.2 MB (linux x64) and 8.5 MB (arm64). Dan's limit is 20 MB.
   Each device module is small: `atem` 19 KB, `streamdeck` 18 KB, `pulse` 16 KB, `mpris` 11 KB, `arctis` 11 KB.
   Most of the size is the runtime, `crypto` and `net` (about 1.4 MB) and the fonts (483 KB). Build tags keep Windows code out of the Linux binary.
3. **A module sleeps until the config uses it.** A missing device is a state (offline, not present), not an error. tally keeps running and tries again with backoff.
4. **No dependency injection framework.** Google Wire is archived (August 2025). `dig` and `fx` use reflection. The wiring is written by hand: one short file that calls the constructors.
5. **Dan's configs are published as examples.** The desk config and the AV config show real setups on the same binary.
6. **Break the config freely now.** Dan is the only user. Move Dan's config in the same commit as the code. Give a clear error for each removed field, for example `moved; use "status": {"source": "headset.output"}`. Add `"version": 2`. Promise stability only when a second person uses the config level.
7. **Public packages in the one tally module first.** See "Public packages".
8. **Windows has the same behaviour, not the same config file.** Each system has its own config. Commands are a good escape hatch. Judge each built-in action by its cost. See "Windows".

## Open points

- `surface` and `config` know 8 keys and 4 dials: the Stream Deck +.
- The example configs use Linux commands, such as `pactl` and `playerctl`. A config cannot move to Windows.

## Layers

```
  app        cli, config schema, one wiring file per system or deck
   |
  modules    headset, recording, media, atem, denon, cec, projector, ...
   |
  core       engine, triggers, controls, modes, sleep      (contracts only)
   |
  look       look/*: view, theme, fonts, render, jpeg444   (view in, pixels out)

  drivers    driver/*: streamdeck, atem, arctis, ...        (no internal/ imports)
```

### Drivers

A driver talks to one device or one protocol. Examples: `streamdeck`, `atem`, `denon`, `cec`, `arctis`.

- It imports no tally package but `clock`, `retry` and `desktopentry`.
- It uses the standard library, or one of the two allowed modules (`godbus/dbus/v5`, `jfreymuth/pulse`).
- It has a small API, its own tests, and a fake or recorded data for tests without hardware.
- It is a public package: `driver/<name>`. See "Public packages".

### Look

The look turns a view into pixels: `look/view`, `look/theme`, `look/fonts`, `look/render` (with `textwidth` and `raster`) and `look/jpeg444`.
A user who wants a different design changes or replaces this layer only.
It is public. It imports no tally package but `jsfmt`.

### Core

The core is the engine loop and what all decks share: controls, triggers, coalescing, modes, sleep and the reporter.

- It knows the contracts only. It imports no module and no driver.
- It owns all control state on one goroutine, as today.

### Modules

A module is one feature. It joins a driver to the contracts. Examples:

| Module | Driver | Gives |
|---|---|---|
| `command` | `os/exec` | The `exec` action, and a status from a command's output |
| `media` | MPRIS (Linux) | The media status, play and pause |
| `atem` | `atem` | The fade-to-black status and action |
| `headset` | `arctis` | The battery and the mode, the mute switch, the auto switch and the pause rules |
| `audio` | PulseAudio | The audio events, which program records, NO MIC, and the mute of the input |
| `camera` | PipeWire, `/dev/video*` | Which program uses a camera, and the Camera + FTB key |
| `denon` | `denon` | The input, power, volume, mute and sound mode, and their actions |
| `cec` | `cec` | Device power, the active source, and remote keys |
| `ir` | `ir`, `lirc` | The one IR queue of the room, its emitters, the code library and `tally ir learn` |
| `hid` | `uinput` (Linux) | The trackpad, the keyboard and the gamepad of a remote, as apps |

- A module does not import another module.
- The headset logic is in the `headset` module, not in the engine.

### App

The app is the program that a user runs: the CLI, the config schema and the wiring.

- The `tally` binary is the config level. Its wiring file lists all the standard modules for its OS.
- A library-level user writes their own wiring file in Go. Go code is the full way to compose tally. The JSON config chooses modules and sets the layout.
- `internal/app` gives the list of modules for each system, in one file per system. `main.go` gives it to `cli.Main`.
- `examples/avdeck` is a library-level `main.go`: its own list of modules and a JSON layout.

## Contracts

The core uses five contracts. They are in `internal/core`, `internal/module` and `internal/engine`. `architecture.md` gives the details.

### 1. Surface

`engine.Surface`: draw a key, draw a panel, set the layout, the brightness and sleep.

Later, a surface can describe its own slots (keys, dials, strip), so that other decks and a network display can join.
This is not necessary for the AV deck, which is a second Stream Deck +.

### 2. Input events

`input.Event`: key and dial down and up, turns and strip taps, each with a time.

### 3. Source

A source gives named state, and tells when it changes.

```go
type Source interface {
	// Open starts the source. It emits the state at the start and at
	// each change.
	Open(env Env, emit func(state.State)) Handle
}
```

- `state.State` has a `Name`, which selects the face of a key, and named `Values`, such as `level` or `title`.
- A status command is a source: its first line is `Name`, and each later `key=value` line is a value.
- The media, ATEM, camera, headset and display modules give sources.
- The Denon will give sources such as `denon.input` and `denon.volume`. CEC will give `cec.power` for each device.
- A key binds to a source by name and maps each state name to a face.

### 4. Action

An action does one thing when a key or dial asks for it.

```go
type Action interface {
	Do(ctx context.Context, x Exec, args []string) Result
}
```

- `exec` is an action: it runs a command. A JSON array in a `press` field is a shortcut for `exec`.
- Modules add named actions, for example `atem.fade`, `audio.mute-input`, and later `denon.input SAT/CBL` or `cec.key play`.
- The core composes actions: `all`, `then` and `wait`.
- Built-in actions are good when they cost little or when they need state that a command cannot give. A command is a good escape hatch for the rest.

### 5. Rule

A rule watches sources and runs actions without a press. Examples: the headset auto switch, the pause when the headset goes to Bluetooth, and the deck sleep when the projector is off.

- A rule is module code that uses `module.Host`: read a state, run an action, set a timer. It runs on the engine loop.
- The rule belongs to its module, not to the core.

### Shared services

Each module gets a clock (`clock.Clock`), a log function and a context. Tests use `clock.Fake`.

## Config

- The JSON config keeps the layout: keys, dials, faces, states, the theme and sleep. A module mounts only when the config uses it.
- Fields bind keys to sources and actions by name: `"status": {"source": "media"}` and `"press": {"action": "camera.toggle", "args": ["camera"]}`.
- A module checks its own section of the config, so its error messages stay with its code.
- A removed field gives a "moved; use ..." error from the module that owns it.
- The config has `"version": 2`.
- `tally check` fails a bad config at build time.

## Windows

The aim is the same behaviour on Windows, for the dual boot of dan-desktop. Each system has its own config, with the same keys in the same places.
Windows is Dan's gaming system. Linux is the work system.

### Rules

- No cgo, as today.
- No `golang.org/x/sys`. The standard `syscall` package has `NewLazyDLL` and `SyscallN`. They are enough to call `hid.dll`, `setupapi.dll`, `user32.dll` and COM interfaces.
- No COM or WinRT module such as `go-ole`. Call the COM interfaces through their vtables. This is more code, but it keeps the dependency rule.

### What Dan's Linux config uses today

Counted from `nix-config/hosts/dan-desktop/stream-deck.nix`:

- **Actions: 15 of 16 are commands.** Only the ATEM fade is Go.
- **Statuses: 7 of 10 are commands.** The media key, the seek dial and the ATEM key are Go.
- **Go does the rest:** the PulseAudio and player events that make the status commands run again, the media title and cover, the ATEM protocol, the Arctis dongle, the rules (pause on Bluetooth, the auto switch, the mute switch), the mic details (which program records, NO MIC), display sleep, and the deck.

So the commands are the easy part on Windows. The Go parts are the real work.

### Audio

`audio-switch` on dan-desktop sets the default output and input, and moves the music stream. `deck-audio` sets volume and mute. `audio-mix` sets the balance of two groups.
On Windows, one small Go package covers all three, through COM:

- `IPolicyConfig` sets the default device. It is not documented, but it is stable since Windows 7, and every tool uses it. Set all three roles (Console, Multimedia, Communications).
- `IAudioEndpointVolume` gives the volume and the mute.
- `IAudioSessionManager2` and `ISimpleAudioVolume` give the volume of each app.
- `IMMNotificationClient` and `IAudioSessionNotification` give the events.

The same package gives the actions and the events. This is better than PowerShell or NirSoft tools: one place and no third-party tools.

On Windows, each app has its own volume, so the music loopback stream of Linux is not necessary.

### The Mix dial

The Mix dial is a balance between a named list of apps and everything else.

| System | Named side | Everything else |
|---|---|---|
| Linux (work) | Music: Spotify | Voices: calls, the default |
| Windows (gaming) | Chat: Discord, Chrome | Games and the rest, the default |

- One built-in action covers both. The config gives the named list.
- On Windows, a new game makes a new audio session at 100 %. tally must see new sessions and set their level at once.
- Chrome has one audio session for all tabs, so YouTube in Chrome counts as chat.
- This can come later.

### Headset

- Windows does not switch the audio device when the headset turns on or off, because the dongle stays plugged in. So the auto switch is useful on Windows too.
- SteelSeries GG runs on Windows for firmware updates. Sonar is off, so Windows works in the normal way and tally switches the Windows defaults.
- **First Windows test:** can tally use the Arctis dongle while GG runs? Shared HID reads probably work. tally's commands to the dongle can conflict with GG.

### What each part needs

| Part | Windows method | Size of the work |
|---|---|---|
| Commands (`exec`) | `os/exec` works. Exit codes for signals differ. | Small |
| Deck | `hid.dll` and `setupapi.dll`, overlapped I/O. A second `streamdeck.Transport`. About 500 lines (`libraries/PLANS.md`). | Medium |
| Headset (Arctis) | The same HID transport as the deck | Small, after the deck |
| ATEM | UDP. Works now. | None |
| Audio: defaults, volume, mute, app volume, events | The COM audio package above | Medium |
| Recording | WASAPI `IAudioSessionManager2`: sessions on capture devices give the program | Medium |
| Display sleep | `RegisterPowerSettingNotification` with `GUID_CONSOLE_DISPLAY_STATE`, on a hidden message window | Medium |
| Media status | `GlobalSystemMediaTransportControlsSessionManager` is WinRT: activation, `IInspectable` and async operations from pure Go | Large, the highest risk |
| Play and pause | The media keys through `SendInput` | Small |
| Start at login | A scheduled task or a Startup shortcut. tally must run in the user session for audio and media. | Small |

### Order

1. The deck and command keys, with interval triggers for the statuses. The layout works at once, with some delay in the status.
2. The headset, and play and pause.
3. Native audio events, so that the audio keys stop polling.
4. Display sleep, and the mic key (which program records).
5. The media key with the title and cover.

## Public packages

Decided: public packages in the one tally module. There is no second `go.mod` and no second repository.

### The rule

A package is public when both are true:

1. It is a driver, a part of the look, or a small helper that the API of a driver or of the look needs.
2. It imports no package of `internal/`.

The core, the module host, the modules, the engine, the config, the CLI and the app stay in `internal/` until their contracts settle.
`TestModuleIndependence` enforces rule 2: a public package imports no package of `internal/`.

### The packages

| Import path | What it is |
|---|---|
| `github.com/danielbodart/tally/driver/streamdeck` | The Stream Deck + over hidraw. Standard library only. |
| `github.com/danielbodart/tally/driver/atem` | The ATEM protocol: the session and the fade to black. Standard library only. |
| `github.com/danielbodart/tally/driver/arctis` | The Arctis Nova 3X dongle over hidraw. |
| `github.com/danielbodart/tally/driver/camuse` | Which program uses a camera (Linux). |
| `github.com/danielbodart/tally/driver/mpris` | The active media player over D-Bus (Linux). |
| `github.com/danielbodart/tally/driver/mutter` | The GNOME display power over D-Bus (Linux). |
| `github.com/danielbodart/tally/driver/pulse` | PulseAudio and PipeWire's pulse server (Linux). |
| `github.com/danielbodart/tally/driver/ir` | The IR codes: RC6, NEC, SIRC, raw and Pronto. Pure: no I/O. |
| `github.com/danielbodart/tally/driver/lirc` | The LIRC API of an IR transceiver (Linux). |
| `github.com/danielbodart/tally/driver/uinput` | A virtual mouse, keyboard and gamepad (Linux). |
| `github.com/danielbodart/tally/driver/harmonyrf` | The RF dongle of Harmony-NG, for a Harmony remote (Linux). |
| `github.com/danielbodart/tally/look/view` | The views: plain data from the engine to the renderer. |
| `github.com/danielbodart/tally/look/theme` | The design tokens, the icons and the presets. |
| `github.com/danielbodart/tally/look/svgicon` | An icon from the text of an SVG file in one colour. |
| `github.com/danielbodart/tally/look/fonts` | The embedded Barlow Condensed fonts and their licence. |
| `github.com/danielbodart/tally/look/render` | A view to SVG. |
| `github.com/danielbodart/tally/look/render/textwidth` | Text widths with the embedded fonts. |
| `github.com/danielbodart/tally/look/render/raster` | The SVG of `render` to pixels. |
| `github.com/danielbodart/tally/look/jpeg444` | A 4:4:4 JPEG encoder. |
| `github.com/danielbodart/tally/clock` | The clock, timers and the fake clock for tests. A driver's options take a `clock.Clock`. |
| `github.com/danielbodart/tally/retry` | The restart loop of the drivers: 1 s, doubling to 30 s. |
| `github.com/danielbodart/tally/desktopentry` | The name of an app id from its desktop file. |
| `github.com/danielbodart/tally/jsfmt` | The JavaScript number and text formats of the SVG and the messages. |

### Why this layout

- The two groups `driver/` and `look/` are the layers of this document. An import path tells the layer.
- The internal layout was already `internal/driver/<name>`, so a path changed only its prefix.
- `streamdeck` is a driver too. Only `internal/surface` imports it, not a module.
- `clock`, `retry` and `jsfmt` are at the root: both groups and the internal packages use them. `desktopentry` is at the root too: two drivers use it.
- The TrueType reader is `look/render/internal/sfnt`. It is safe only for the embedded, trusted fonts. So it is not public, and Go lets only `look/render/...` import it.

### What stays internal

- `face` and `panel`: they read a `state.State`, and `state` is a core contract.
- `input`: a core contract between the surface and the engine.
- `surface`: it reads the config.
- `art`: the cover cache of the engine. It is I/O plumbing, not a driver of a device.
- `core`, `state`, `module`, `engine`, `config`, `jsonx`, `cli`, `app`, the modules, `golden`, `testkit` and `transcript`.

### The API

- A public API is what a user needs: what tally uses, and the types, errors and options of that API.
- The parsers of a wire format, the test seams and the constants for use inside a package are not exported.
- A public package has no package state that a user can change. `theme.LCD()`, `theme.Now()` and `theme.Weights()` are functions, and the key sizes are constants.
- `driver/atem`, `driver/streamdeck`, `look/render` and `clock` have an example (`example_test.go`).

### Later

1. Give a package its own `go.mod` only when someone needs it without tally's dependencies. `streamdeck` is the most likely.
2. Move a package to its own repository only when it has its own users.

This keeps one repository, one CI and one version. A user who imports one package gets tally's `go.mod` in their `go.sum`, but the linker leaves out the code that they do not use.
Many users will copy a package or fork the repository, not import it. The public API is fixed from the first day, so keep it small.

## Order of work

1. **AV deck.** Done: the `denon`, `cec` and `ir` modules, in `examples/avdeck`. Next is the Pi wiring (`av-control.md`).
2. **Windows.** Follow the order in "Windows".

These two do not depend on each other. Either can come first.
