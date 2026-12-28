# tally as building blocks

This document is the design for the next shape of tally: a set of building blocks with clean contracts between them.
It is the preparation for two new uses: the AV deck on a Raspberry Pi (`av-control.md`) and tally on Windows.

## Status

This is a plan. No code exists yet.
The rules of `go-port.md` still apply. The library rules of `libraries/PLANS.md` still apply.

## Aim

tally is not a product that tries to do everything, as Bitfocus Companion or the Elgato app do.
It is source code that a person owns and changes, often with a coding agent.

- A user takes the full source. They keep the blocks they need and change or remove the rest.
- A user can also fork the whole project and rewrite it.
- So the important thing is clean interfaces and contracts between the parts, not a plugin system or a large config language.

The test of a clean contract is the **delete test**: to remove a feature, a user deletes its package and one line of wiring. Nothing else breaks.

## What is generic and what is specific today

| Part | Today | Problem |
|---|---|---|
| `streamdeck`, `atem`, `render`, `raster`, `sfnt`, `jpeg444` | Standard library only, no tally imports | None. These are good blocks now. |
| `engine` | The loop, controls, triggers, modes, sleep | Also has feature logic: `headset.go` (427 lines), the recording state, `needs`, the auto switch and the ChatMix. |
| `config` | One schema | `CommandKey` and `Dial` have fields for one headset (`Headset`, `Recording`, `Needs`). Each new device adds fields to the core types. |
| `provider` | Interfaces | Good, but one interface for each device (`Headset`, `Recorders`, `Sources`, `SourceMute`, `Fade`, ...). The list grows with each device. |
| `platform` | One wiring file for Linux | `Set` has one field for each provider (13 now). Each new device adds a field. |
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
| `recording` | PulseAudio | Which program records |
| `denon` | `denon` | The input, power, volume, mute and sound mode, and their actions |
| `cec` | `cec` | Device power, the active source, and remote keys |

- A module does not import another module.
- The headset logic in `engine/headset.go` moves to the `headset` module.

### App

The app is the program that a user runs: the CLI, the config schema and the wiring.

- There is one wiring file for each system or deck: for example the desk on Linux, the desk on Windows, and the AV deck on the Pi.
- A wiring file lists the modules in Go code. **Go code is the main place where a user composes tally.** The JSON config sets the layout only.
- This replaces the `platform.Set` struct with a list of modules.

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
- **Built-in actions make a config portable.** `audio.volume +5` works on Linux and Windows. `pactl set-sink-volume` works on Linux only.

### 5. Rule

A rule watches sources and runs actions without a press. Examples: the headset auto switch, the pause when the headset goes to Bluetooth, and the deck sleep when the projector is off.

- A rule runs on the engine loop, with a narrow API: read a state, run an action, set a timer.
- The rule belongs to its module, not to the core.

### Shared services

Each module gets a clock (`clock.Clock`), a log function and a context. Tests use `clock.Fake`, as today.

## Config

- The JSON config keeps the layout: keys, dials, faces, states, the theme and sleep.
- New fields bind keys to sources and actions by name: `"status": {"source": "denon.input"}` and `"press": {"action": "denon.input", "args": ["SAT/CBL"]}`.
- A module checks its own part of the config, so its error messages stay with its code.
- The old fields (`Headset`, `Recording`, `Needs`) keep working until Dan's config moves. Then they go.
- `tally check` still fails a bad config at build time.

## Windows

The aim is the same desk setup on Windows, with the same config where possible.

### Rules

- No cgo, as today.
- No `golang.org/x/sys`. The standard `syscall` package has `NewLazyDLL` and `SyscallN`. They are enough to call `hid.dll`, `setupapi.dll`, `user32.dll` and COM interfaces.
- No COM or WinRT module such as `go-ole`. Call the COM interfaces through their vtables. This is more code, but it keeps the dependency rule.

### What each part needs

| Part | Windows method | Size of the work |
|---|---|---|
| Commands (`exec`) | `os/exec` works. Exit codes for signals differ. | Small |
| Deck | `hid.dll` and `setupapi.dll`, overlapped I/O. A second `streamdeck.Transport`. About 500 lines (`libraries/PLANS.md`). | Medium |
| Headset (Arctis) | The same HID transport as the deck | Small, after the deck |
| ATEM | UDP. Works now. | None |
| Audio events, mute, inputs | WASAPI: `IMMDeviceEnumerator`, `IMMNotificationClient`, `IAudioEndpointVolume`, through COM vtables | Medium to large |
| Recording | WASAPI `IAudioSessionManager2`: sessions on capture devices give the program | Medium |
| Display sleep | `RegisterPowerSettingNotification` with `GUID_CONSOLE_DISPLAY_STATE`, on a hidden message window | Medium |
| Media status | `GlobalSystemMediaTransportControlsSessionManager` is WinRT: activation, `IInspectable` and async operations from pure Go | Large, the highest risk |
| Play and pause | The media keys through `SendInput` | Small |
| Start at login | A scheduled task or a Startup shortcut. tally must run in the user session for audio and media. | Small |

Do the work in this order: commands and the deck first, so that a deck with command keys works. Then the headset, display sleep, audio, recording, and the media status last.

## Public packages

`libraries/PLANS.md` plans to extract the Stream Deck and ATEM packages to their own repositories later.
A smaller first step is possible:

1. Move the drivers and the look from `internal/` to public packages in the same module, for example `github.com/danielbodart/tally/streamdeck`.
2. Keep the core, the modules and the app in `internal/` until their contracts settle.
3. Move a package to its own repository only when other people use it.

This keeps one repository and one version, and other people can import the blocks.

## Order of work

1. **Contracts.** Add `Source` and `Action`. Make the status command and `exec` the first implementations. No change of behaviour: the golden tests and Dan's config must pass as they are.
2. **Built-in keys.** Make the media and ATEM keys sources and actions.
3. **Headset and recording.** Move their logic from `engine` to modules, with rules. The old config fields keep working.
4. **Wiring.** Replace `platform.Set` with a list of modules for each system.
5. **Public packages.** Move the drivers and the look out of `internal/`.
6. **Windows.** Follow the order in "Windows".
7. **AV deck.** Add the `denon` and `cec` modules and the Pi wiring (`av-control.md`).

Steps 6 and 7 do not depend on each other. Either can come first.

## Open questions

1. Is Go code the correct place for composition, with JSON for the layout only?
2. When can the old config fields go: after Dan's config moves, or never?
3. Public packages in the same module first, or separate repositories at once?
4. Which Windows features matter most: the deck and commands only, or the headset and audio as well?
