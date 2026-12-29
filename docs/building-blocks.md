# tally as building blocks

This document is the design for the next shape of tally: a set of building blocks with clean contracts between them.
It is the preparation for two new uses: the AV deck on a Raspberry Pi (`av-control.md`) and tally on Windows.

## Status

This is a plan. No code exists yet.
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

## What is generic and what is specific today

| Part | Today | Problem |
|---|---|---|
| `streamdeck`, `atem`, `render`, `raster`, `sfnt`, `jpeg444` | Standard library only, no tally imports | None. These are good blocks now. |
| `engine` | The loop, controls, gestures, triggers, modes, sleep | Also has feature logic: `headset.go` (458 lines), the recording state, `needs`, the auto switch and the ChatMix. |
| `config` | One schema | `CommandKey` and `Dial` have fields for one headset (`Headset`, `Recording`, `Needs`). The `camera` key kind is a feature in the core schema too. Each new device adds fields to the core types. |
| `provider` | Interfaces | Good, but one interface for each device (`Headset`, `Recorders`, `Cameras`, `Sources`, `SourceMute`, `Fade`, ...). The list grows with each device. |
| `platform` | One wiring file for Linux | `Set` has one field for each provider (14 now). Each new device adds a field. |
| `surface` and `config` | 8 keys and 4 dials | Fixed to the Stream Deck +. |
| Example configs | Commands such as `pactl` and `playerctl` | These run only on Linux. A config cannot move to Windows. |

The core knows too much about Dan's desk. The AV deck would add a Denon, CEC and a projector in the same way, and the core would grow again.

## Target layers

```
  app        cli, config schema, one wiring file per system or deck
   |
  modules    headset, recording, media, atem, denon, cec, projector, ...
   |
  core       engine, triggers, controls, modes, sleep      (contracts only)
   |
  look       theme, fonts, render, raster, sfnt, jpeg444   (view in, pixels out)

  drivers    streamdeck, atem, denon, cec, arctis           (no tally imports)
```

### Drivers

A driver talks to one device or one protocol. Examples: `streamdeck`, `atem`, `denon`, `cec`, `arctis`.

- It imports nothing from tally.
- It uses the standard library only.
- It has a small API, its own tests, and a fake or recorded data for tests without hardware.
- It is a candidate for a public package. See "Public packages".

### Look

The look turns a view into pixels: `theme`, `fonts`, `render`, `raster`, `sfnt` and `jpeg444`.
A user who wants a different design changes or replaces this layer only.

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

- A module does not import another module.
- The headset logic in `engine/headset.go` moves to the `headset` module.

### App

The app is the program that a user runs: the CLI, the config schema and the wiring.

- The `tally` binary is the config level. Its wiring file lists all the standard modules for its OS.
- A library-level user writes their own wiring file in Go. Go code is the full way to compose tally. The JSON config chooses modules and sets the layout.
- `internal/app` gives the list of modules for each system, in one file per system. `main.go` gives it to `cli.Main`.
- `examples/avdeck` is a library-level `main.go`: its own list of modules and a JSON layout.

## Contracts

The core uses five contracts. The first two exist now.

### 1. Surface (exists)

`engine.Surface`: draw a key, draw a panel, set the layout, the brightness and sleep.

Later, a surface can describe its own slots (keys, dials, strip), so that other decks and a network display can join.
This is not necessary for the AV deck, which is a second Stream Deck +.

### 2. Input events (exists)

`input.Event`: key and dial down and up, turns and strip taps, each with a time.

### 3. Source

A source gives named state, and tells when it changes.

```go
// State is what a source shows now. Name selects the face of a key,
// as the first line of a status command does today. Values carries
// the numbers and the text of a panel, for example "level" or "label".
type State struct {
	Name   string
	Values map[string]string
}

type Source interface {
	// Run sends the state at start and at each change, until ctx ends.
	Run(ctx context.Context, emit func(State))
}
```

- A status command is a source: its first line is `Name`.
- The built-in media and ATEM keys become sources.
- The Denon gives sources such as `denon.input` and `denon.volume`. CEC gives `cec.power` for each device.
- A key binds to a source by name and maps each state name to a face, as states do today.

### 4. Action

An action does one thing when a key or dial asks for it.

```go
type Action interface {
	Do(ctx context.Context, args []string) Result
}
```

- `exec` is an action: it runs a command. A JSON array in a `press` field stays a shortcut for `exec`.
- Modules add named actions, for example `denon.input SAT/CBL`, `cec.key play` or `audio.volume +5`.
- Built-in actions are good when they cost little or when they need state that a command cannot give. A command is a good escape hatch for the rest.

### 5. Rule

A rule watches sources and runs actions without a press. Examples: the headset auto switch, the pause when the headset goes to Bluetooth, and the deck sleep when the projector is off.

- A rule runs on the engine loop, with a narrow API: read a state, run an action, set a timer.
- The rule belongs to its module, not to the core.

### Shared services

Each module gets a clock (`clock.Clock`), a log function and a context. Tests use `clock.Fake`, as today.

## Config

- The JSON config keeps the layout: keys, dials, faces, states, the theme and sleep. It also lists the modules to start.
- New fields bind keys to sources and actions by name: `"status": {"source": "denon.input"}` and `"press": {"action": "denon.input", "args": ["SAT/CBL"]}`.
- A module checks its own part of the config, so its error messages stay with its code.
- The old fields (`Headset`, `Recording`, `Needs`) go in the same commit that adds their replacement. Dan's config moves in the same step. tally gives a "moved; use ..." error for each one.
- The config has a `"version"` field.
- `tally check` still fails a bad config at build time.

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

Decided: start with public packages in the one tally module.

1. Move the drivers and the look from `internal/` to public packages in the same module, for example `github.com/danielbodart/tally/streamdeck`.
2. Keep the core, the modules and the app in `internal/` until their contracts settle.
3. Give a package its own `go.mod` only when someone needs it without tally's dependencies. `streamdeck` is the most likely.
4. Move a package to its own repository only when it has its own users.

This keeps one repository, one CI and one version. A user who imports one package gets tally's `go.mod` in their `go.sum`, but the linker leaves out the code that they do not use.
Many users will copy a package or fork the repository, not import it. The public API is fixed from the first day, so keep it small.

## Order of work

1. **Contracts.** Add `Source` and `Action`. Make the status command and `exec` the first implementations. No change of behaviour: the golden tests and Dan's config must pass as they are.
2. **Built-in keys.** Make the media, ATEM and camera keys sources and actions.
3. **Headset and recording.** Move their logic from `engine` to modules, with rules. Remove the old config fields, and move Dan's config in the same commit.
4. **Wiring.** Replace `platform.Set` with a list of modules for each system.
5. **Public packages.** Move the drivers and the look out of `internal/`.
6. **Windows.** Follow the order in "Windows".
7. **AV deck.** Add the `denon` and `cec` modules and the Pi wiring (`av-control.md`).

Steps 6 and 7 do not depend on each other. Either can come first.

### Status of the v2 refactor

The refactor follows the build sequence of the v2 design. Its steps are not the steps above.

| Step | What | Status |
|---|---|---|
| 0 to 3 | Safety net, example swap, pure extractions, contracts and the command module | Done |
| 4 | The state model, config schema version 2, the media module, `{field}` fills. Dan's scripts and config moved. | Done |
| 5 | The audio module: recording, needs, the mute of the input, the `audio` topic. The engine applies the overlays of the modules. Dan's config moved. | Done |
| 6 | The display module: the `display` source and topic. The core's `sleep` follows any source by name: `"sleep": {"source": "display", "state": "off"}`. | Done |
| 7 | The ATEM and camera modules: the `atem` section, source and `atem.fade` action, with the fade state machine and a device lane for each switcher; the `camera` section, source, actions and overlay. The camera key is a plain key. Dan's config moved. | Done |
| 8 | The headset module: the `headset` section (the slots by id), source, rules (the auto switch, the mute switch, the ChatMix wheel, the pause of the media by the media module's actions), overlays and guards. The Arctis protocol is `driver/arctis`. `internal/status` and `internal/provider` are gone. Dan's config moved. | Done |
| 9 | The wiring: `internal/app` lists the modules of each system, and `cli` takes the list (`cli.System`). `platform` is gone. `examples/avdeck` shows the library level. `TestModuleIndependence` checks the import rules and the delete test. The fakes of each module's drivers are in the module (`atemtest`, ...). | Done |
| 10 | Public packages: the drivers and the look out of `internal/` | Next |
| 11 | The AV modules: `denon`, `cec` and `ir`, one commit each, in the slots of `examples/avdeck` | |

Nothing from version 1 stays.
