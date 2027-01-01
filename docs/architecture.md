# Architecture and rules

This file gives the rules, the packages, the dependency and concurrency rules, and the test gates of tally.
`building-blocks.md` gives the building blocks, their contracts and the public packages.

## Rules

These are Dan's decisions. They override the design documents.

1. Rendering is pure Go with the standard library only: own font, shaping and raster code (`look/render/internal/sfnt`, `look/render/raster`).
   Do not use `golang.org/x/image` or `github.com/go-text/typesetting`: they bring in `golang.org/x/text` and `golang.org/x/sys`.
   No wasm, no resvg, no Rust, no cgo.
2. `driver/streamdeck` and `driver/atem` use the standard library only.
   A public package has no package state that can change, no `init` work, no reflection, a small API and its own tests.
3. Commands have no timeout.
4. Allowed third-party modules: `github.com/godbus/dbus/v5`, `github.com/jfreymuth/pulse` and `github.com/flynn/noise`, with its `golang.org/x/crypto` and `golang.org/x/sys`. Nothing else. See "Third-party modules".
5. Providers are behind interfaces, with one wiring file per system (`internal/app`). Every package must build for `GOOS=windows`.
6. Prefer the cleaner design to compatibility. Dan is the only user, so a config change can break the schema.
   Move Dan's config in nix-config in the same step, and give a clear error for each removed field.

## Commands

The README gives the commands: `./run check`, `./run test`, `./run build`, `./run release` and `./run render`.
Run them through mise: `mise exec -- ./run test`.
`./run check` also checks that only the allowed modules link.

The race detector needs cgo, so a C compiler.
NixOS has none on the PATH, so `./run test` runs the tests in `nix shell nixpkgs#gcc`.

Tests must not sleep for time. Use `clock.Fake`.

## Packages

The packages outside `internal/` are public: the drivers (`driver/*`), the look (`look/*`) and the helpers `clock`, `retry`, `jsfmt` and `desktopentry`.
A public package imports no package of `internal/`. `building-blocks.md` ("Public packages") gives the rule.

| Package | What it is |
|---|---|
| `main.go` | Calls `cli.Main` with `app.New`. `-ldflags "-X main.version=..."` sets the version. |
| `internal/app` | The wiring of the `tally` binary (the config level): `New` gives a `cli.System` with every standard module of the system, in the order of the wiring, and the drivers of the system. `app_linux.go` has the real drivers. `app_other.go` has commands, the ATEM and the Denon; the other modules have no driver there, so their sources stay `none`. The order is the order of the overlays (`module.Overlay`): `command`, `atem`, `denon`, `camera`, `audio`, `headset`, `media`, `display`, `cec`, `ir`, `hid`. `With` takes the play-room drivers (`Drivers`), so a simulator can take their place. |
| `internal/app/sim` | The simulator of the play room (`tally sim`, [docs/simulator.md](simulator.md)): a model of the Denon, the projector and the CEC sources, with the drivers of the `denon`, `cec`, `ir` and `hid` modules. It is wiring. It also starts the surfaces of the config. It can read the wire format of the codec driver `driver/ir`, and it imports no other driver. |
| `internal/cli` | Arguments, USAGE, the daemon, `check`, `render`, `calibrate`, `theme`. `System` is its input: the modules, the decks and `Close`. `Main(version, system, ...)`. It knows no module and no driver. `render --live` reads a source once through `module.Reader`. `tally <module> ...` runs the command of a module (`module.Commander`), such as `tally ir learn`, until a signal. `surfaces.go` joins each surface of the config to its `internal/player`; the daemon does it only with `--surfaces`. A wiring function does no I/O: a driver opens only when its module mounts or reads. |
| `examples/avdeck` | The library level: a `main.go` with its own `cli.System` (the command, `denon`, `cec` and `ir` modules) and a JSON layout. Its tests check the layout and draw the deck in five states with a fake receiver (`testdata/*.png`). |
| `internal/config` | Types and checks of the config, schema version 2, over `jsonx`. `Load` and `Parse` take the module registry: each module's `Section` checks its own top-level section and gives its "moved" errors. The status forms (`SourceRef`) and the action forms (`ActionRef`) are checked and resolved here. The surfaces beside the deck (`Surface`, `surfaces.go`): the home keys, the hard keys, and the page of each source. `KeySlot`, `DialSlot` (the id, else the place), `Names`, `CheckKeyArea`. The list of a list dial (`List`). The pages (`Page`, `When`, `PageKeySlot`, `PageDialSlot`, `AllKeys`, `AllDials`), and the checks that each `page.show` names a page and each `surface.find` a surface. `Error` is `jsonx.Error`. |
| `internal/jsonx` | The ordered JSON reader (`Parse`, `Object`, `Undefined`) and the check helpers (`Obj`, `Str`, `Num`, `Whole`, `Bool`, `Argv`, `Fail`, `Catch`, `Error`). A module checks its own config section with them. |
| `internal/engine` | One loop, a model of the room, and one controller for each kind of surface. There are two kinds: the deck, and a player (`Player`, `player*.go`): a remote with pages, hard keys and apps, which does its own gestures. `Engine` (`engine.go`) has the loop and the modules. `Surface`, `ArtCache`, `Deps`. The `module.Host` of the modules and the overlays of the slots (`host.go`), the bindings of slots to sources and the topics (`bind.go`). A `first` status is one binding over the bindings of its rules: each state of a rule's source picks the first rule that matches. The model is shared: the keys (`key.go`, `running.go`: the state, the presses that run, when the ring goes round, the failure mark; it tells its viewers when it changes), the live source (`live.go`), the presses (`press.go`) and the one work queue (`work.go`): it decides which steps show, in which order, and when they go. A surface only lays them out. A `reporter` is the surface that a press came from: it shows the error. A surface owns a `stepper` (`stepper.go`) for its navigation steps. The deck (`deck.go`, `deck*.go`) has all that belongs to the Stream Deck only: the pages, the gestures, the strip and its controls, the dials, the configuration mode, the brightness and the sleep. The sleep watches the source that the config's `sleep` names, by name. |
| `internal/core` | The contracts: `Source`, `Handle`, `Action`, `Exec`, `Result` (a tree), `ActionRef`, `SourceRef`, `Vars`, `Env`. `Executor`: the leaf actions by name and the composite actions `all`, `then`, `wait`, `if` (with its `Test`). `Plain` (text for a panel). `Lane` and `Lanes` (device lanes), `AcquireBoth`. `Show`. `Steps` and `Executor.RunSteps`: the leaves of an action with their status, by the paths of `Failures`. The names of the built-in actions and sources of the engine (`builtin.go`): `deck.brightness`, `page.show`, `page.back`, `page`, `surface.find`. Building blocks: `Serial` (one more run, not many), `Coalescer` (dial ticks and targets), `Debounce` (on `clock.Clock`). |
| `internal/module` | `Module`, `Provides` (the source, action and topic names that a module owns, and its apps: `App` and `Session`, for a surface with pages), `Section` (with `Moved`, `Signal`: an infrared code by its names, for a hard key of a surface, and `Args` and `Link`: a second check phase in which a section checks the names that it uses in other sections), `CheckEnv` (with `KeyStatus` and, in `Link`, `SourceArgs`), `Host` (with `Listen`, `Refresh`, `Followers` and `Redraw` for the rules of a module), `Overlay`, `Guard` and `Refusal` (a guard refuses a press; the core logs it and flashes the refusal face for `FailFor`), `KeySource` (the source `key:<slot>`: the selected state of a key), `Registry` (the wiring builds it; it asks each module for its names), `Sampler` (the sample states of a source, for `tally render`), `FaceSampler` (the sample faces of a module's overlays, for `tally render`: the module of a key's status gives all its samples), `Uses` (the names that a parsed section uses, so their modules mount), `Reader` (a module that reads a source once, for `tally render --live`), `FailFor` (the time of a failure face), `Commander` (a module with its own command line, `tally <name> ...`). `Overlay` applies in the order of the wiring; `Ctx` gives the state, the selected state, the hold and the faces of the other states. |
| `internal/module/modtest` | Tests only: a fake `Host` with a loop, a busy count and a fake clock. |
| `internal/modules/command` | The command module: the `exec` action, the `exec` source (a status from a command), the `follow` source. `Parse` reads the one output form into a `State`. `os/exec`, no timeout, not killed at the stop. A signal gives 128 + the signal. `ChildEnv` drops `TALLY_LIBRARY_PATH`. |
| `internal/modules/audio` | The audio module: the `audio` topic, the `audio.recording` source (`on` or `off`, the field `app`), the `audio.needs` source (`missing` with the field `input`, or `ok`), the `audio.mute-input` and `audio.unmute-input` actions (only with a sound server), the `audio` section (`recording` and `needs` by key id) with its overlays (the program that records, NO MIC), and the "moved" errors of the old key fields. `Linux` adapts `driver/pulse`. |
| `internal/modules/media` | The media module: the `media` source (name `playing`, `paused`, `stopped` or `none`, and the track fields), the `media` topic, the `media.pause-playing`, `media.resume` and `media.forget-pause` actions (the module holds the pause, and forgets it when it does not hold), the `media` section (`hosts`), and the "moved" errors of the old media key. `Linux` adapts `driver/mpris`. |
| `internal/modules/display` | The display module: the `display` source (name `on`, `off`, or `none` with no session bus or no Mutter, no fields) and the `display` topic. It only tells the state; the core's `sleep` follows it by name. A missing bus is a state: one log line, then quiet retries. `Linux` adapts `driver/mutter`. |
| `driver/mutter` | The GNOME display driver with `godbus/dbus/v5` (Linux only): `PowerSaveMode` of `org.gnome.Mutter.DisplayConfig`, as `On`, `Off` or `None`. It does not poll. It logs a failure only when it differs from the last one. |
| `driver/pulse` | The PulseAudio driver with `jfreymuth/pulse` (Linux only; PipeWire's pulse server too): device events, the programs that record (the GNOME Shell rule), the inputs, the mute of the default input. Live test: `-tags live`. |
| `internal/modules/atem` | The ATEM module: the `atem` section (the switchers by name), the `atem` source (name `offline`, `live`, `black` or `fading`, with `host`, `switcher`, `to` and `progress`), the `atem.fade` action, and the fade state machine. Each switcher has its device lane (its name) and a transport lane (its connection). `Net` adapts `driver/atem`. The "moved" errors of the old ATEM key and of `host`. |
| `internal/modules/denon` | The Denon module: the `denon` section (the receivers by id, `host` and `port`), the sources `denon.power`, `denon.input`, `denon.live`, `denon.volume`, `denon.inputs` and `denon.sound-mode`, and the actions `denon.power`, `denon.input`, `denon.volume`, `denon.mute` and `denon.raw`. Each receiver has its device lane (its id) and a transport lane (its telnet connection). An action shows its change at once and then sends the query of that value; each value from the receiver wins. `Net` adapts `driver/denon`. See `docs/modules/denon.md`. |
| `internal/modules/camera` | The camera module: the `camera` section (the camera of a key, by the key's id), the `camera` source, the `camera.toggle` and `camera.power` actions, and the overlay of the key: the ring of a fade, the words of a hold, the name of the program and the failure face. It links to `exec`, `atem` and `atem.fade` by name. `Linux` adapts `driver/camuse`. The "moved" errors of the old camera key, of `power` and of `device`. |
| `internal/modules/headset` | The headset module: the `headset` section (`output`, `mic`, `mix`, `chat`, `batteryLow`, `batteryCritical`, `pauseMedia`, `autoSwitch`; the slots by id), the `headset` source (`none`, `off`, `on` or `bluetooth`, with `battery`, `charge`, `mic`, `game`, `chat`), the rules (the auto switch, the mute switch to `audio.mute-input` and `audio.unmute-input`, the ChatMix wheel to `Host.Aim`, the pause by `media.pause-playing`, `media.resume` and `media.forget-pause`), the overlays and guards of the output and mic keys, and the "moved" errors of `headset` on keys and dials. It reads the output key's state from `key:<id>`. `Linux` adapts `driver/arctis`. With no dongle, the state is `none` and the module is quiet. |
| `internal/modules/cec` | The HDMI-CEC module: the `cec` section (`adapter`, `osdName`, `every`, the devices by id and HDMI path), the `cec.power` source (`on`, `standby`, `warming`, `cooling`, `absent`, `offline` or `none`, with `path`, `address`, `name`, `vendor`, `type`, `active`), the `cec.active` source, and the actions `cec.standby`, `cec.on`, `cec.standbyAll`, `cec.key` and `cec.raw`. The scanner finds the devices by path: the logical addresses move. Each device has its device lane (its id); the adapter has one transport lane. `bus_linux.go` adapts `driver/cec`; `Kernel()` gives no driver on other systems. See `docs/modules/cec.md`. |
| `driver/cec` | HDMI-CEC over the Linux kernel CEC API with `syscall` ioctls: the structs of `linux/cec.h`, `Open`, `Info`, `Claim` (a recording address; it never takes another program's), `Follow`, `Transmit`, `Messages`, `Events`, `Release`. The messages and their readers, `Answer` (what a follower owes), and the remote keys. The adapter is Linux only; the messages build everywhere. |
| `driver/arctis` | The Arctis Nova 3X dongle over hidraw: battery, power, mode, mute switch, ChatMix. Its own types; it knows no engine. |
| `driver/atem` | The ATEM protocol: the session layer and the fade to black commands. Standard library only. |
| `driver/denon` | The telnet protocol of Denon and Marantz receivers on TCP 23. Standard library only. `Dial`, `Send`, `Events`, `Parse` (typed messages), `State` (with `Inputs`). One connection; the queries at each connect; 100 ms between commands and 1 s after `PWON`; a poll after 30 s with no line, a new connection after 60 s; the backoff of `retry`. `denontest` is a fake receiver on TCP that takes one client only. |
| `internal/modules/ir` | The IR module: the `ir` section (the emitters, and the target devices with their protocol and codes), the one IR queue of the room (the emitters are its consumers; a send takes its device lane, then an emitter), the `ir.send` and `ir.raw` actions, the `ir` source (`ready`, `busy` or `absent`, with `device`), and `tally ir learn` (`module.Commander`). A missing device is `absent`; the module opens it again with backoff. `LIRC` adapts `driver/lirc` (Linux). `lirctest` is a fake LIRC device. See `docs/modules/ir.md`. |
| `driver/ir` | The IR codes, pure: the encoders and decoders of RC6 (modes 0 and 6), NEC (`nec`, `necx`, `nec32`) and Sony SIRC (12, 15, 20 bits), raw pulses, Pronto hex, `Split` of received pulses into frames and `Runs` of a press. The values are the scancodes of the Linux kernel. `testdata` has captures of Dan's Sky remote. |
| `internal/modules/hid` | The mouse, keyboard and gamepad module: the apps `hid.trackpad`, `hid.keyboard` and `hid.gamepad` of a remote. Its driver is a `Target`: `Uinput` is this computer (Linux), `LogOnly` writes the log. With no target, the apps do not open. |
| `driver/uinput` | A virtual mouse, keyboard and gamepad on Linux, with `/dev/uinput`. On other systems `Open` gives `errors.ErrUnsupported`. |
| `driver/harmonyrf` | The RF dongle of Harmony-NG over hidraw, for a Harmony remote: the start, the table of the remotes, the pairing, the queue of each remote, and frames of 28 bytes. `harmonyrftest` is a model of the dongle, the air and the radio of the remote. |
| `internal/radio` | The radio of a remote. It alone imports `driver/harmonyrf`. `Carrier` is a `secure.Below` over the dongle, and `Both` joins it with the cable. `Command` is `tally radio`. `airsim` runs the model for the real programs. |
| `driver/lirc` | The LIRC API of Linux with `syscall` ioctls: the features, the carrier, the duty cycle, the transmitter mask, the send of a pulse train and the receive of mode2 samples. On other systems `Open` gives `errors.ErrUnsupported`. |
| `driver/camuse` | Which program uses a camera: PipeWire links and `/dev/video*` users (Linux only). |
| `driver/mpris` | The MPRIS driver with `godbus/dbus/v5` (Linux only): `Media` (the track and its changes) and the player control. Follows playerctl 2.4 rules. Live test: `-tags live`. |
| `internal/state` | `State`: the name that picks a face, named fields, `Busy`, `Quick`. Every source emits one. The engine keeps one for each slot. |
| `internal/face` | A face as the config gives it (`Spec`, `State`, `States`, `Image`), `Merge`, and the rules that pick and fill a face from a state (`Select`, `SelectState`, `Fill`, `Image`). |
| `internal/panel` | A dial's panel as the config gives it (`Spec`, `Kind`), `Track`, and `View`: the panel view from a state (`LevelOf`, `BalanceOf`, `TrackOf`). The list convention (`ListSpec`: `count`, `<item>.<i>`, `<value>.<i>`, `<current>`) and `ListView`. |
| `look/view` | Plain data from the engine to the renderer: `Key`, `Face`, `Panel`, `List`, `Strip` (one part of a view over the whole strip). Comparable with `==`, so optional values use `Has...` flags, not pointers. |
| `internal/input` | Input events: `KeyDown`, `KeyUp`, `DialDown`, `DialUp`, `DialTurn`, `StripTap`, `Lost`, each with a time. |
| `look/theme` | Tones, icons (the AV icons are SVG files in `icons/`, read with `svgicon`), colours, the fixed tokens (`KeySize`, `LCD()`, `Now()`, `Weights()`), the presets (`native`, `night`, `colours`) and `Layout` with `Defaults()` and `Original()`. The name order is the order of the error messages. |
| `look/svgicon` | Reads an icon from the text of an SVG file in one colour: only its paths stay. The config uses it for an icon from a file. |
| `look/fonts` | The three Barlow Condensed TTFs and OFL, embedded. |
| `look/render` | View to SVG. `Measurer`, `Rasterizer`, `Renderer`. The list panel (`list.go`) and the strip view (`strip.go`): a panel draws its part of the 800 × 100 view. Their golden files are Go's own, in `testdata/list` and `testdata/strip`. |
| `look/render/internal/sfnt` | TrueType reader and shaper, standard library only: `liga` and `kern`. Only for the embedded, trusted fonts, so it is not public: only `look/render/*` can import it. |
| `look/render/textwidth` | Text widths over `sfnt`. |
| `look/render/raster` | Pure Go rasteriser of the SVG that `render` writes, over `sfnt`. |
| `look/jpeg444` | 4:4:4 baseline JPEG at quality 100. The standard `image/jpeg` writes 4:2:0 only, which blurs saturated colours. |
| `jsfmt` | JS-compatible number and text formats, kept so that the golden fixtures stay valid. |
| `clock` | `Clock`, `Timer`, `Real()`, `Fake`. `Sleep`, `Every`. |
| `retry` | `Loop`: the restart loop of the drivers. It waits 1 s, then doubles the wait to 30 s. A run of more than 30 s resets the wait. |
| `desktopentry` | `Dirs`, `Lookup`, `Names`: the `Name` of `<app id>.desktop` in the XDG data directories. `camuse` and `pulse` use it for a program from a portal. |
| `internal/golden` | Test helper: reads `testdata/golden`; `ComparePixels` is the pixel rule; `Diff.Residual`; `ReadPNG`. |
| `driver/streamdeck` | Stream Deck + over hidraw. `List`, `Open`, `New` (a `Transport` of another system), the `Deck` methods, `Event`, `Model`. `List` also gives other Elgato models, for the "found <models>" log. |
| `internal/surface` | The deck adapter: discovery, cache, render, encode, send, events. A drawing error logs "cannot draw <slot>: <reason>" and keeps the deck. A write error loses the deck. |
| `internal/player` | The adapter of a player, such as the Harmony remote ([harmony-remote.md](harmony-remote.md)). `Show` takes a `view.Book` and never blocks. It draws the book into blocks, and gives the events of `internal/module` for the touches, the keys and the trackpad. |
| `internal/player/wire` | The messages and the blocks between tally and a player. It has no I/O. |
| `internal/player/link` | One session with a player over a `Carrier`: the newest book, each event once and in order, the movement of a trackpad. |
| `internal/player/secure` | The encryption and the pairing: a `Carrier` on top of another one. It uses only its key file. |
| `internal/player/wire/frozen` | The messages that bring a new program to a player. They never change. |
| `internal/player/update` | Gives a player the program of this tally: a `Carrier` on top of `internal/player/secure`. |
| `internal/player/udp` | The `Carrier` over the USB cable. |
| `internal/player/playertest` | Tests only: a player in Go that can draw its screen, and a net that loses, repeats and delays frames. |
| `internal/art` | Cover cache: memory 16, disk 200, fetch limits. |
| `internal/testkit` | Fakes for tests: the surface, the topics, the covers and the log. They write text lines to a `Tape`. `testkit.Main` is the `TestMain` of each package: it fails when a goroutine of the tests lives on. It imports no module. |
| `internal/modules/*/*test` | Tests only: the fakes of a module's drivers, in the module, so a delete of the module deletes them too. `commandtest.Runner`, `atemtest.Fade` and `Dial`, `lirctest.Device`, `cameratest.Cameras`, `mediatest.Media` and `Player`, `audiotest.Audio`, `cectest.Bus`. The fake headset dongle is in the tests of `engine`, `cli` and `transcript`. |
| `internal/transcript` | Tests only. Runs `examples/desk.json` on the fakes of `testkit` and of the modules, step by step, against `testdata/transcript`. |

### Dependency rules

- `look/*`, `jsfmt`, `clock`, `retry`, `desktopentry`, `input`, `jsonx`, `state`, `core`, `module`, `face`, `panel`, `config` and `engine` use no system integration: no `os/exec`, no D-Bus, no HID, no network.
- The core building blocks import only these tally packages:
  `state` none; `jsonx` only `jsfmt`; `core` only `clock` and `state`; `module` only `core`, `state`, `clock`, `jsonx`, `jsfmt` and `view`; `face` only `view`, `theme`, `jsfmt` and `state`; `panel` only `view`, `face`, `jsfmt` and `state`.
  So they never import `config`, `engine`, a module or a driver. `config` imports `jsonx`, `core`, `module`, `face` and `panel`, not the reverse. It knows no module: the registry gives the names and the sections.
- A module (`internal/modules/*`) imports `core`, `module`, `state`, `clock`, `retry`, `jsonx` and `jsfmt`, `view` and `theme` for its overlays, and its own driver (`driver/*`). It never imports `engine`, `config` or another module. Two modules link by names only. Only its adapter file imports the driver: a file of one system (`*_linux.go`, or a `//go:build` line), or `net.go` for a driver that runs on every system. A codec driver (`driver/ir`) does no I/O, so any file of its one module (`ir`) can import it. Another module cannot. A driver belongs to one module.
- A test helper package (its name ends in `test`, such as `modtest` or `atemtest`) is free, but it never imports another module.
- A driver (`driver/*`) imports no tally package but `clock`, `retry` and `desktopentry`. So it imports no module, no `engine` and no `config`.
- The look (`look/*`) imports no tally package but `jsfmt` and other look packages.
- A public package (outside `internal/`) imports no package of `internal/`.
- `engine` imports `module` and `core`, never a module, a driver, `look/render`, `surface`, `cli` or `app`. It sends views.
- `config` never imports a module, a driver, `engine`, `look/render`, `surface`, `cli` or `app`.
- `internal/player` never imports a module, a driver, `engine`, `config`, `surface`, `cli` or `app`. It gives the events of `internal/module`.
- Only the wiring imports a module: `internal/app`, `examples/*`, and tests. `cli` imports no module and no driver. `testkit` imports no module.
- Only a module imports a driver. The simulator `internal/app/sim` can import a codec driver. The deck driver `driver/streamdeck` is the exception: only `internal/surface` imports it.
- No package imports `x/image` or `go-text` (rule 1). Only `look/render/textwidth` and `look/render/raster` import `look/render/internal/sfnt`. Go itself enforces this.
- The restart loop of the providers and the follow command is in `retry`.
- `TestModuleIndependence` (`deps_test.go`, at the root) checks these rules with `go/parser`, on the files of every system. `TestViolations` plants one bad import for each rule.

The delete test: to remove a module, delete its package and its line in each wiring file (`internal/app`, `examples/*`). The tests that wire it change too.

### Concurrency rules

1. One engine loop goroutine owns all control state and runs the topic listeners and the emits of the sources.
2. The engine inbox is an unbounded queue. A post never blocks.
3. `Surface.DrawKey` and `DrawPanel` never block. They keep the newest view per slot and signal the sender. The newest wins.
4. A command runs in its own goroutine and posts its `Result` to the inbox.
5. Timers come from `clock.Clock`. A timer posts to the inbox.
6. The streamdeck read loop may block on its `Events` channel. The surface reads it and posts to the engine, which never blocks. So the chain cannot deadlock.

The rules of the v2 design. Tests depend on them.

- C1. All I/O runs off the loop, at the same time. Actions run in their own goroutines (`Spawn`); two presses run at once. There is no global lock and no queue for each key.
- C2. Serialisation is only per device. A device lane (core, `Host.DeviceLane(name)`, one for each target device, shared by all modules) orders the commands to one device. A transport lane (the IR queue, the CEC adapter, a telnet link) is private to its module. A command takes its device lane, then its transport lane, always in this order (`core.AcquireBoth`), so it cannot deadlock.
- C3. The composite actions are core. `all` runs its steps at the same time, with no cancel of the others; its code is the first non-zero code in order. `then` stops at the first failure; the later steps are `Skipped`. `wait` waits for a source state or a delay on `clock.Clock`, with no timeout unless set. A pending wait counts as parked. While it is pending, its binding refreshes: once when it starts, on the source's natural topics (`core.Topical`), and every `Wait.Every` if set. The refreshes count as work. `if` reads the state of its source now through the same watch (it waits for a first state, parked, with no timeout). Its result has the test as child 0 and its steps after it; the step that does not run is `Skipped`.

- I1. Only the loop changes state; all else posts.
- I2. `Spawn` counts as work from the call until its result is on the loop. The own goroutine of a source does not count; only its posts do. `Settle` waits until all work is parked.
- I3. One emit gives one draw, unless the view is equal.
- I4. Topics debounce by 50 ms on `clock.Clock` (`core.TopicDebounce`), and so does a follow command. An interval does not debounce; its first fire is after one period. A source that starts sends one event, so its listeners run about 50 ms after the start.
- I5. `Stop` ends the context, stops the tickers and the topics, closes the sources, stops the modules and drops the posts. A command that runs is not killed.
- I6. A failed status gives the default state, logs once for each new message and never warns. A shared source logs one line, with its name and no slot: `status: <source> exited N: ...`. A failed press or turn logs and shows the failure face for 1500 ms; a composed action logs one line for each failed step, with its path (`all[1].then[0]`). The waiting ring shows after 200 ms.
- I10. A slot's name in the log is its config `id`, else `key N` or `dial N`.
- I7. A press ends with a refresh of the slot's status.
- I8. The loop never blocks and does no I/O.
- I9. No global lock and no queue for each key: lanes are per device (C2).

A module is mounted only when the config uses it: when a status, an action, a wait or a trigger names a source, an action or a topic that the module provides (`Provides`), or when the config has the module's section. There is no guess from a prefix. The command module is used when a key or a dial can run a command.

## Third-party modules

`go.mod` requires `github.com/godbus/dbus/v5` v5.1.0, `github.com/jfreymuth/pulse` v0.1.3 and `github.com/flynn/noise` v1.1.0.
Noise needs `golang.org/x/crypto`, and that needs `golang.org/x/sys`. The secure link of the Harmony remote uses it, so that tally has no key exchange of its own design.

Commands to check again:

```sh
mise exec -- go mod graph
mise exec -- go list -deps ./internal/... . | grep '\.'   # third-party packages that link
GOOS=windows mise exec -- go list -deps . | grep '\.'
```

## Golden tests

`testdata/golden` is a fixed set of fixtures. The TypeScript version of tally recorded it once, before the port to Go.
Nothing writes it now. G1 to G4 draw with `theme.Original()`, the sizes of that time.
G5 and G7 use Dan's desk (`examples/desk.json`) with the defaults. Go writes their files, `testdata/render` and `testdata/transcript`.

| Gate | Test | Pass rule |
|---|---|---|
| G1 SVG | `render` on the views of each case, with a replay `Measurer` from `widths.json.gz` (an unknown call fails), then with `textwidth` | SVG bytes equal `svg/<case>.svg` |
| G2 Width | `textwidth` against every entry of `widths.json.gz` | float64 bits equal. Each other result needs Dan's approval, with the list. It must still give equal SVG in G1. |
| G3 Pixels | `raster` on each golden SVG, at each scale in `cases.json` | `golden.ComparePixels(...).Pass()` (below) for every case |
| G4 JPEG | `jpeg444` on each scale-1 PNG that has a JPEG | SOF0 sampling factors `0x11` for all three components; decoded pixels within 3 per channel of `jpeg/<case>.jpg` |
| G5 End to end | `internal/cli` `TestRenderParity`: `tally render` on `examples/desk.json`, with and without `--faces`, against `testdata/render` | Same file list (`files.json`), in order; each SVG equal to `svg/<file>.svg`; each PNG passes the pixel rule against `png/<file>` |
| G5 Presets | `internal/cli` `TestRenderPresets`: `tally render` on `examples/desk.json` with the `night` and `colours` presets, against `testdata/render-presets/<preset>` | As G5, for the run without `--faces` |
| G6 Behaviour | Config cases and vectors | Messages and values equal |
| G7 Transcript | `internal/transcript`: each `testdata/transcript/*.script` on Dan's desk config | Text equal to its `.golden` file |

### Pixel rule (G3)

Two rasterisers give a little different anti-aliasing on the same shapes. So the rule is strict on flat areas and loose on edges.
A pixel is flat when its 3 x 3 neighbourhood in the golden image has one colour. All other pixels are edge pixels.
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
A change to a limit needs Dan's approval.

Known residual: the stroker of `look/render/raster` is not Skia's. So some faces with curved stroked icons (the headset, the fade-to-black circle) and `deck.png` miss the strict rule: a flat pixel next to a stroke differs by up to 32, or the edge share is 0.994. `golden.Diff.Residual` is the limit for these cases. The tests list each such case and fail only on a case that is worse. The test flag `-g3strict` of `render/raster` fails on them too.

### Config fixtures (G6)

- `config/cases.json.gz`: each case has JSON text, and either `error` (the exact message) or `parsed` (the config as `JSON.stringify` wrote it: absent fields are left out).
- `config/load-errors.json`: tally gives `<path>: cannot read: ` and `<path>: not JSON: `, then its own reason.
- A state named `__proto__` is kept. The fixtures lose it, so the test expects the difference.
- Schema version 2 changed the cases on purpose. Each case text has `"version": 2`, and the cases that used a moved form use the new form. `go test ./internal/config -run TestGoldenCases -update` writes the errors and the configs again from Go. Review the diff before you commit it.

### Render files (G5)

`testdata/render` holds the files of `tally render --faces` on `examples/desk.json`. Go writes them.
To write them again, run `mise exec -- go test ./internal/cli -run TestRenderParity -update`.
Look at the new PNG files, and review the diff before you commit it.

### Presets

A preset is fixed data in `look/theme/presets.go`: the colours of each tone and of the strip, the live style, and what the accent of a key does in each tone.
`theme.Colors.Preset` names the preset. `""` is `native`, the default. The main colours of `Colors` apply on top of the preset.
`KeyLayout.LiveStyle` is `fill`, `outline` or `""`. `""` follows the preset. Use `Layout.LiveStyle()` to read it.
`KeyLayout.OnStyle` is `tone`, `corners` or `""`, the same way. Use `Layout.OnStyle()` to read it. `look/render/onstyle.go` draws the corners.
`KeyLayout.LiveDot` adds a dot before the state word: in the strip's level colour for an `active` key in the outline style, and in the colour of the word for a `running` key. `look/render/key.go` draws it in the face SVG, so the PNG gets it from the rasteriser.
A value that is the same as the preset's value is stored as `""`. So it follows the preset when the preset changes.
The `native` preset is the design. Its renders must stay byte for byte the same: G1 to G5 and G7 check this.

`testdata/render-presets` holds the files of `tally render` on Dan's desk with `night` and with `colours`. Each key of the desk has an `accent`. Only the `colours` run shows them: native and night ignore them.
To write them again, run `mise exec -- go test ./internal/cli -run TestRenderPresets -update`. This also writes `sheet.png`: the three decks side by side.
Look at the PNG files and `sheet.png`, and review the diff before you commit it.


### Transcripts (G7)

A script is one step per line, on a fake clock. After each step, the test waits until the engine has no work. Then it writes the commands that ran, the newest view of each key and panel that drew, the log lines and the calls to the fakes. The lines of one step are sorted, because commands run at the same time.
`internal/transcript/rig_test.go` is the only file that builds the engine. When code moves, change only that file, and keep the golden files the same.
To write the golden files again, run `mise exec -- go test ./internal/transcript -update`. Review the diff before you commit it.
`internal/cli/daemon_test.go` starts the whole daemon on the desk config with a fake for each provider. It checks the first draws and which provider streams start.
