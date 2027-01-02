# tally

tally is a daemon for the Elgato Stream Deck + on Linux. One JSON file sets what each key and dial does and shows. The keys and the LCD strip use one design: "Broadcast desk", like a vision mixer. Solid colours show the state from across the room.

![The deck as tally draws it](docs/deck.png)

> A *tally light* is the red lamp on a studio camera. It tells the room which camera is live.

- Keys run commands. A status command selects what the key shows.
- Dials run a command for each turn and for a press. The panel above a dial shows a level, a balance or the track that plays now.
- A key can fade a Blackmagic ATEM to black and show its state.
- A camera key turns a camera on and off, fades its ATEM to black, and shows which program uses the camera.
- A key can have a long press and a double tap.
- A media key shows what the last active player plays, with its cover.
- The design is in the binary, with its fonts. You do not install other files. The config can change the sizes and the font weights.

## How it works

These are the terms of this document:

- **Key**: one of the 8 buttons with a screen.
- **Dial**: one of the 4 knobs below the keys. You can turn a dial and push it.
- **Strip**: the LCD strip between the keys and the dials. It is 800 × 100 px.
- **Panel**: the part of the strip above one dial. It is 200 × 100 px.
- **Face**: the image that a key shows: an icon, a label and a state word.
- **State**: what a key or a dial shows now. A state has a name and fields.
- **Status**: a command or a source that gives the state.
- **Source**: a part of tally that gives a state, with no command.
- **Action**: what a key or a dial does when you push or turn it.
- **Trigger**: an event that makes a key or a dial run its status again.
- **Module**: a part of tally that adds sources, actions, triggers and a section of the config.
- **Page**: a set of keys and dials that shows in place of some keys and dials of the config.
- **Journal**: the systemd journal, where tally writes its log.

How tally works:

- **Keys.** A key has a `press` command and a `status` command. The first line of the status output selects a state. Each state sets the icon, the label, the state word and the colour.
- **Refresh.** A key or a dial runs its status again after its own commands. It also runs it on its triggers: a change in the sound server, a change of the media player, a fixed interval, or a line from a command.
- **Dials.** tally adds the turns while a command runs. When the command ends, one command gets the total. Thus a fast turn does not queue a hundred commands.
- **Panels.** The command of a dial can print the new state. The panel then shows it immediately. If the command prints nothing that the panel can read, tally runs the status command.
- **Touch.** A tap on a panel is a press of the dial below it.
- **Faults.** If the deck is not there, tally waits for it. After an unplug, tally opens the deck again. A command that fails shows FAILED on its key for 1.5 s, and tally writes it to the journal. An ATEM that tally cannot reach shows OFFLINE. tally connects again when the ATEM comes back.
- **Sleep.** The deck can turn off while a source has a state. On GNOME, it can turn off when the monitors go off. Any touch on the deck turns it on again and does nothing else. See [Sleep](#sleep).
- **Headset.** With a SteelSeries Arctis Nova 3X, a key shows the battery, the Bluetooth mode and when the headset is off. The mute switch on the headset controls the mic. See [Headset](#headset).
- **Stop.** On SIGTERM, tally clears the deck.

Only one program can use the deck. Stop StreamController or Bitfocus Companion before you start tally.

## Install

### With Nix and home-manager

Pin a [release](https://github.com/danielbodart/tally/releases) tag. The package is the binary of that release, which Nix gets by its hash. Only the release tags have a package. Trunk has no package.

```nix
inputs.tally = {
  url = "github:danielbodart/tally/v<VERSION>";
  inputs.nixpkgs.follows = "nixpkgs";
};
```

```nix
imports = [ inputs.tally.homeModules.default ];

services.tally = {
  enable = true;
  settings = builtins.fromJSON (builtins.readFile ./tally.json);
};
```

The module options:

| Option | Default | What it does |
|---|---|---|
| `enable` | `false` | Runs tally as a systemd user service with the graphical session. The service always restarts. |
| `package` | the flake's package | The tally package to run. |
| `settings` | `{"version": 2}` | The layout. It becomes the JSON file that tally reads. It must have `version = 2`. |
| `checkConfig` | `true` | Runs `tally check` on the settings when you build the configuration. A bad layout stops the switch, not the service. |
| `path` | `[ pulseaudio playerctl systemd pipewire ]` | Packages that go in front of the PATH of the service. They are for the commands of your layout, for example `playerctl` and `pactl`. tally itself uses only `pw-dump`, to see which program uses a camera. |
| `playerctld` | `true` | Turns on `services.playerctld`. Then `playerctl --player playerctld` controls the player that played last, as the GNOME media keys do. tally starts after it. A D-Bus file in your data directory makes a D-Bus call start the same systemd unit. Thus only one playerctld runs. |

Your user must have read access to the deck. On NixOS, the `uaccess` udev tag gives this access to the user at the seat. The vendor ID of Elgato is `0fd9`.

### Without Nix

Each green build of trunk is a [release](https://github.com/danielbodart/tally/releases/latest). A release has a binary for x64 and arm64, and a systemd user unit. It also has `tally-remote-harmony`, the program for a [Harmony remote](docs/harmony-remote.md), and `tally-start-harmony`, which starts it. Use the program and the binary of the same release. The binary also has the program inside, for the [updates](docs/harmony-remote.md#updates-over-the-link) of the remote. The binary is static: it needs no libraries.

```sh
base=https://github.com/danielbodart/tally/releases/latest/download
install -D -m 755 <(curl -fsSL $base/tally-linux-x64) ~/.local/bin/tally
curl -fsSL --create-dirs -o ~/.config/systemd/user/tally.service $base/tally.service
mkdir -p ~/.config/tally && cp examples/desk.json ~/.config/tally/config.json
systemctl --user enable --now tally
```

## Commands

```sh
tally --config FILE                          # run the daemon
tally --config FILE --surfaces               # also start the surfaces beside the deck, such as a remote
tally --config FILE --surfaces --virtual-inputs
                                             # also make a virtual mouse, keyboard and gamepad for a remote
tally check --config FILE                    # check the layout, and exit
tally render --config FILE --out DIR         # draw every face as PNG files
tally render --config FILE --out DIR --live  # also run each status once, and draw the deck as it is now
tally render --config FILE --out DIR --faces # also write each key face alone, without the key area's margin
tally render --config FILE --out DIR --config-mode
                                             # also draw the configuration mode, as config-mode-*.png
tally calibrate [--config FILE] [--inset N] [--offset-x N] [--offset-y N]
                                             # show the test pattern on every key
tally theme [--config FILE]                  # print the values that the configuration mode saved
tally radio --surface NAME [--replace]       # check the radio dongle of a remote, pair it and measure
tally theme --reset                          # remove the values that the configuration mode saved
tally sim --config FILE [--speed N]          # run the deck with a simulated play room
tally --version
```

`tally sim` runs the deck with no Denon, CEC bus or IR unit. See [`docs/simulator.md`](docs/simulator.md).

`remote/` has a second program, for a Logitech Harmony touchscreen remote. `tally sim` can use it. See [`docs/harmony-remote.md`](docs/harmony-remote.md).

Use `render` to see a layout without the deck. It writes each state of each key and panel, and `deck.png`, the full deck. The files:

- Each `key-*.png` is the 120 × 120 image that the deck gets, with the key area applied.
- With `--faces`, each `face-*.png` is the face alone.
- The output key and the mic key of the [`headset` section](#headset) also get their headset faces, as `key-<n>-headset-*.png`.
- A key in the `recording` list of the [`audio` section](#the-audio-section) also gets `key-<n>-recording-*.png`.
- A key in its `needs` also gets `key-<n>-needs-missing.png`.
- A key with `longPress` also gets the ring of a hold, as `key-<n>-hold-30.png`, `-70` and `-100`.
- A camera key gets each state, and `live-app`. It also gets the hold on READY and FTB, as `key-<n>-ready-hold-30.png` and so on. It also gets the fade to each target at 0, 30, 70 and 100 %, as `key-<n>-fading-ftb-30.png` and so on.

## The layout

The file has a version, the core fields and one section for each module. All fields except `version` are optional.

```json
{
  "version": 2,
  "brightness": 70,
  "keyArea": { "inset": 3, "offset": { "x": -3, "y": 0 } },
  "keys": [ ... ],
  "dials": [ ... ],
  "pages": { ... },
  "theme": { ... },
  "sleep": { ... },
  "audio": { ... },
  "media": { ... }
}
```

- `version`: the schema of the file. It must be `2`. A file without it fails `tally check`. To move a version 1 file, see [Moved in version 2](#moved-in-version-2).
- `brightness`: 0 to 100.
- `keyArea`: the part of the screen of each key that shows under the key cap. See [Calibrate the key area](#calibrate-the-key-area).
- `keys`: up to 8. Keys 0 to 3 are the top row, from left to right. Keys 4 to 7 are the bottom row. Use `null` for a blank key.
- `dials`: up to 4, from left to right. Use `null` for a dial that does nothing and a blank panel.
- `pages`: other sets of keys and dials. See [Pages](#pages).
- `theme`: the sizes, spaces and font weights of all keys and panels. See [Theme](#theme).
- `sleep`: the deck turns off while a source has a state, for example while the monitors are off. See [Sleep](#sleep).
- `audio`: the keys that show the programs that record, and the inputs that they need. See [The `audio` section](#the-audio-section).
- `media`: the settings of the media source. See [The `media` source](#the-media-source).
- `atem`, `camera` and `headset`: the sections of these modules. See [Modules](#modules).

A command is always a list of strings, for example `["playerctl", "next"]`. tally does not use a shell. To use a shell, write `["sh", "-c", "..."]`.

### Modules

The `tally` binary has these modules. Each module adds its sources, actions, triggers and section:

- Command: the `exec` action, a status from a command, and the `follow` trigger. See [States](#states), [Actions](#actions) and [Triggers](#triggers).
- Media: the `media` source, trigger and actions, and the `media` section. See [The media key](#the-media-key) and [The `media` source](#the-media-source).
- Display: the `display` source and trigger. See [The `display` source](#the-display-source).
- Audio: the `audio` trigger, sources and actions, and the `audio` section. See [The `audio` section](#the-audio-section).
- ATEM: the `atem` source, the `atem.fade` action, and the `atem` section. See [The ATEM](#the-atem).
- Camera: the `camera` source, its actions, and the `camera` section. See [The camera key](#the-camera-key).
- Headset: the `headset` source and section. See [Headset](#headset).
- Denon: the power, input, volume, mute and sound mode of a Denon receiver, and the `denon` section. See [`docs/modules/denon.md`](docs/modules/denon.md).
- CEC: the `cec.power` and `cec.active` sources, the CEC actions, and the `cec` section. See [`docs/modules/cec.md`](docs/modules/cec.md).
- IR: the `ir` source, the `ir.send` and `ir.raw` actions, the `ir` section and `tally ir learn`. See [docs/modules/ir.md](docs/modules/ir.md).
- Strip controls (core): the `strip` section, the controls dial and the big views of a dial. See [`docs/modules/strip.md`](docs/modules/strip.md).

### States

A key or a dial shows a state. A state has a name and fields. A status gives the state. A status is a command or a source of tally:

| Status | What it is |
|---|---|
| `["cmd", "arg"]` | A command. Its output gives the state. |
| `{"cmd": ["cmd", "arg"]}` | The same command, in the long form. |
| `{"source": "media"}` | A source of tally. Add `"args": [...]` if the source takes arguments. |

The output of a status command gives the state by these rules:

1. Line 1, trimmed, is the name of the state.
2. Each subsequent line of the form `key=value` is a field. tally trims the key and the value. It ignores the other lines.
3. If line 1 has a `=`, it is a field, and there is no name line. Then the field `state` gives the name.
4. Empty output, or a command that fails, gives the default state: no name and no fields.

For example, `deck-audio source status` prints:

```
live
level=88
```

The state is `live`, with the field `level` = `88`. The status of a balance dial can print only `position=-20`.

A key selects its face by the name of the state. If no state of the key has the name, the key uses the state `default`, if it has one. `{field}` in a `label`, a `sub` or an `image` becomes the value of that field. If the state does not have the field, `{field}` becomes empty, and then the field of the key itself shows.

#### A status from more sources

A key can show one state from two sources or more. `first` is a list of rules. Each rule is a status with `when`: a list of state names. The key shows the state of the first rule whose source shows one of its names. The last rule has no `when`: it gives the state when no rule before it matches. The state keeps the name and the fields of its source.

```json
"status": {
  "first": [
    { "source": "denon.live", "args": ["SAT/CBL"], "when": ["live"] },
    { "source": "cec.power", "args": ["sky"] }
  ]
}
```

This key shows `live` when the receiver shows the Sky input. Else it shows the power of the Sky puck: `on`, `standby`, `warming` and so on. Give a face for each state name that can come.

Each rule's source runs as a status of its own: other keys can use the same source. The key waits until each rule up to the one that matches has a state. A refresh runs the source of each rule again. A `first` cannot be in a rule.

#### The state of another key

The source `key` gives the state of another key, by its `id`: `{"source": "key", "args": ["Sky"]}`.

- The name of the state is the name of the key's state that the key shows, such as `live`. It is `default` when the key uses its `default` state. The fields are the fields of the state.
- Use it to show one state on two controls, or to test it in an `if`. Thus a rule such as "Sky is live" is in one place.
- The key must have an `id` and a `status`.
- The status of that key cannot use the source `key`. So no state comes back to its key.

This key is bright when Sky is live, else dim. A press shows the page `sky` only when Sky is live:

```json
{
  "label": "Controls",
  "status": { "first": [
    { "source": "key", "args": ["Sky"], "when": ["live"] },
    { "source": "denon.power" }
  ] },
  "states": { "live": {}, "default": { "tone": "dim" } },
  "press": {
    "if": { "source": { "source": "key", "args": ["Sky"] }, "state": "live" },
    "then": { "action": "page.show", "args": ["sky"] }
  }
}
```

A failed status shows the default state, and tally writes the failure to the journal. Some keys or dials can use the same status. Then the status runs one time, and tally writes one line with no key name: `status: deck-output-status exited 1: ...`.

### Actions

`press`, `longPress`, `doubleTap` and the `turn` and `press` of a dial are actions. An action is one of these:

| Action | What it does |
|---|---|
| `["cmd", "arg"]` | Runs the command. |
| `{"action": "media.pause-playing", "args": [...]}` | Runs an action of tally by its name. `args` is optional. |
| `{"all": [action, ...]}` | Runs the actions at the same time, and waits for all of them. |
| `{"then": [action, ...]}` | Runs the actions one after the other. It stops at the first action that fails. |
| `{"wait": {"delay": "300ms"}}` | Waits for a time. |
| `{"wait": {"source": "media", "state": "paused", "timeout": "2s"}}` | Waits until the source shows the state. At the timeout, the wait fails. An optional `reason` gives the text of that failure, such as `"did not turn on in 120 s"`. |
| `{"wait": {"source": {"cmd": ["studio", "video", "status"]}, "state": "on", "every": "2s"}}` | The same, and runs the status again every 2 s during the wait. |
| `{"if": {"source": ..., "state": "on"}, "then": action, "else": action}` | Runs `then` if the source shows the state now, else runs `else`. `else` is optional. See [Conditions](#conditions). |
| `{"task": "Sky on", "do": [action, ...]}` | Runs the actions one after the other, as `then`. The work queue on the strip shows them as one task. See [Tasks](#tasks). |
| `{"each": ["sky", "bluray"], "except": "sky", "do": action}` | Runs a copy of the action for each item, at the same time, as `all`. See [Each](#each). |

The actions of tally:

| Action | What it does |
|---|---|
| `media.pause-playing` | Pauses the active player, if it plays. tally holds the pause. |
| `media.resume` | Plays again the player that `media.pause-playing` paused, if the pause still holds. The pause holds while the same player is the active one, and it stays paused. Then tally drops the pause. |
| `media.forget-pause` | Drops the pause, so `media.resume` does nothing. |
| `audio.mute-input` | Mutes the default input of the sound server. |
| `audio.unmute-input` | Unmutes the default input of the sound server. |
| `deck.brightness` | Sets the brightness of the deck. See [Deck brightness](#deck-brightness). |
| `page.show` | Shows a page. See [Pages](#pages). |
| `page.back` | Shows the page before the last `page.show`. See [Pages](#pages). |
| `surface.find` | Makes a remote vibrate and flash, until you have it. See [Find the remote](docs/harmony-remote.md#find-the-remote). |
| `controls.next`, `controls.first` | Show the next or the first controls on the strip. See [`docs/modules/strip.md`](docs/modules/strip.md). |

tally also drops the pause in these conditions. Then it writes one line to the journal:

- Another player becomes the active one.
- You play the player after tally saw it paused.

A wait runs its source again when it starts. Thus it sees the result of the steps before it. During the wait, it also runs the source again on the trigger of the source: the media source on `media`. A status command has no trigger: give it `every`. A wait has no timeout if you do not give one.

A time is a number with a unit, such as `300ms`, `2s` or `1m`. `tally check` checks each name and each time.

When a step of `all` or `then` fails, tally writes one line for each step that failed. The line gives the place of the step in the action: `scene press all[1]: bad exited 1: ...`.

#### Conditions

An `if` runs an action only when a source has a state. Use it for a device whose power command is a toggle. For example, the IR power code of the Sky puck turns the puck off when it is on. This step sends the code only when the puck is not on:

```json
{
  "if": { "source": { "source": "cec.power", "args": ["sky"] }, "not": ["on", "warming"] },
  "then": { "action": "ir.send", "args": ["sky", "power"] }
}
```

- `source` is the source to test: a name, or any form of a status.
- `state` is a state name, or a list of names. The test holds when the source shows one of them.
- `not` is the opposite: the test holds when the source shows none of them. Give `state` or `not`, not both.
- `then` is the action to run when the test holds. `else` is the action to run when the test does not hold. `else` is optional. Each one is one action. To run more actions, use a `then` list in it.

The test reads the state of the source now. If the source has no state yet, the test waits for its first state, with no timeout. The test is the first step of the `if`. The step that does not run shows as skipped on the strip. If the test cannot read its source, it fails, and no step runs. In the journal, the steps of an `if` have the places `if[0]` (the test), `if[1]` (`then`) and `if[2]` (`else`).

#### Tasks

A task gives a name to a group of steps, such as "Sky on". The work queue on the strip shows the task as one entry. See "The work queue" in [`docs/modules/strip.md`](docs/modules/strip.md).

```json
{
  "task": "Sky on",
  "do": [
    { "action": "ir.send", "args": ["sky", "power"] },
    { "wait": { "source": { "source": "cec.power", "args": ["sky"] }, "state": "on", "timeout": "120s" } }
  ]
}
```

- `task` is the name. It can use the vars of the action, such as `{value}`.
- `hint` is optional. It tells the user what to do while the task runs, such as `"Press its power button"`. The work queue shows it.
- `do` is a list of actions. They run one after the other, as in `then`.
- The steps need not be alike. Here the IR code has no check, and the wait checks it. The task is done when the wait is done.
- A task cannot hold another task.

#### Each

`each` runs one action for each item of a list, at the same time.

```json
{
  "each": [{ "item": "sky", "name": "Sky" }, { "item": "bluray", "name": "Blu-ray" }],
  "except": "sky",
  "do": { "task": "{name} standby", "do": [{ "action": "cec.standby", "args": ["{item}"] }] }
}
```

- An item is a string, or an object of strings with the field `item`.
- tally makes a copy of `do` for each item. In the copy, `{item}` and each field of the item become their values.
- `except` is a value of `item`, or a list of values. These items get no copy.
- tally makes the copies when it reads the config. The other vars, such as `{value}`, stay for the run.

### Keys

| Field | What it does |
|---|---|
| `id` | The name of the key in the journal, such as `mic`. Letters, digits, `_`, `.` and `-`. Each id must be unique among the keys and the dials. A key without an id is `key 0` (its position) in the journal. |
| `press` | The [action](#actions) to run on a press. |
| `longPress` | The action to run when you hold the key. See [Gestures](#gestures). |
| `doubleTap` | The action to run when you tap the key two times. See [Gestures](#gestures). |
| `status` | The [status](#states) that gives the state. |
| `icon`, `label`, `sub`, `tone`, `accent`, `iconColor` | The face of the key itself. A state replaces these fields one by one. |
| `image` | An image behind the face: a URL, usually `"{art}"`. See [The media key](#the-media-key). A file is a `file://` URL, such as `"file:///home/dan/.config/tally/logos/sky.png"`: use it for a logo. |
| `imageOverlay` | The opacity of the black layer on the image, from 0 to 1. The default is `0.55`. |
| `states` | A map from a state name to a face. See below. |
| `refresh` | The triggers that run `status` again. See [Triggers](#triggers). |
| `title` | The heading of the work queue on the strip. The default is the label or the id. While the action runs, the key shows its state `running`. See [What runs](#what-runs). The state `failed` shows after the action failed. How long it stays: see "A failed press" in [`docs/modules/strip.md`](docs/modules/strip.md). |

The [`audio` section](#the-audio-section) names a key by its `id`. It uses the key to show the program that records, and NO MIC.

The name of the state selects the face, and its fields fill `{field}`. See [States](#states).

The fields of a face:

- `icon`: a built-in icon, or your own path on a 24-unit grid: `{"d": "M4 4h16v16H4z", "filled": false}`. The built-in icons are `speaker`, `speaker-off`, `headset`, `headset-off`, `camera`, `camera-off`, `play`, `pause`, `previous`, `next`, `fade-to-black`, `mic` and `mic-off`. The `-off` icons have a diagonal line through them, for a muted or off state. For the AV deck, there are also the logos `sky`, `google`, `nintendo-switch`, `playstation`, `steam`, `bluray` and `dvd`, and the icons `disc`, `pc`, `monitor`, `power`, `bulb`, `back`, `up`, `down`, `left`, `right`, `ok` and `home`. [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) gives their sources. [`look/render/testdata/icons/sheet.png`](look/render/testdata/icons/sheet.png) shows all the icons in each preset. An icon can also come from a file: see [Icons from a file](#icons-from-a-file).
- `label`: the name, in capitals. A long label goes on two lines, and becomes smaller if necessary.
- `sub`: the state word below the label.
- `tone`: the colours.
- `accent`: the colour of the key itself, as `#RRGGBB`. Only the `colours` [preset](#presets) uses it. The other presets ignore it.
- `iconColor`: the colour of the icon, as `#RRGGBB`, in place of the colour of the tone. All presets use it. Put it on a state, such as the brand colour of a logo when its source is live.

#### Icons from a file

Set `icon` to the `file://` URL of an SVG or a PNG file. Use it for a logo:

```json
"icon": "file:///home/dan/.config/tally/logos/sky.svg"
```

- An SVG file has one colour. tally draws it in the colour of the tone, as a built-in icon. Thus it fits each preset.
- tally reads these SVG elements: `path`, `rect`, `circle`, `ellipse`, `line`, `polyline`, `polygon` and `g`. It ignores the colours and the stroke width of the file. The theme sets them.
- tally keeps only the paths. Comments, titles, metadata and editor data do not go into the face.
- The `viewBox` of the file fits the icon box. A 24-unit grid, as in Lucide or Simple Icons, has the size of a built-in icon.
- These give an error: other elements, `transform`, `clip-path`, `mask`, `filter`, a gradient, `fill-rule="evenodd"` and more than one colour. The SVG file is 64 KiB at most.
- A PNG file shows in its own colours. It is 512 KiB and 512 × 512 px at most.
- `tally check` reads the file. A file that is missing or bad gives an error at the path of the icon. tally reads the file again when it loads the config again.
- `blink`: only in a state. See below.

`blink` has these rules:

- `true` makes the key blink while it is in the state.
- `false` stops the blink of a built-in state, such as FTB of the camera key.
- The key changes between the tone of the state and the `idle` tone. The icon and the words stay.
- All keys that blink, blink together, at the rate of `theme.blink`.
- The failure face does not blink.
- A face that tally sets in place of the state does not blink. Examples are OFF and BLUETOOTH of the headset, and NO MIC.
- While the deck sleeps, no key blinks.

```json
"states": { "muted": { "icon": "mic-off", "sub": "Muted", "tone": "alert", "blink": true } }
```

| Tone | Key | Use |
|---|---|---|
| `idle` | dark grey, white text | the default |
| `active` | green `#2BD46A` | the selected one of a group |
| `on` | amber `#FFB000` | a thing that is on, such as the camera |
| `live` | dark grey, green state word | a mic that is live |
| `alert` | red `#D61F26` | black, muted |
| `dim` | faded grey | not there: no player, offline |
| `running` | dark grey, amber state word | what runs: a press, or a device that warms up |

The table gives the colours of the `native` preset. The other [presets](#presets) give other colours to the same tones.

### Gestures

A key can have a long press and a double tap. Each is an [action](#actions), as `press` is. Both are optional.

```json
{ "label": "Speakers", "press": ["audio-switch", "Speakers"], "longPress": ["deck-audio", "sink", "toggle"] }
```

- A key with no `longPress` and no `doubleTap` acts immediately, when you push it.
- A key with `longPress` runs its `press` when you release it in less than 500 ms. At 500 ms, `longPress` runs while the key is still down. The release then does nothing.
- While you hold the key, a ring goes clockwise along its edge from the top. The ring starts at 200 ms, so a tap shows no ring. The ring is full at 500 ms.
- The ring is amber on a dark face. If amber does not show on the face, the ring has the colour of the label, for example white on red.
- A key with `doubleTap` waits 250 ms after you release a tap. If you push it again in that time, `doubleTap` runs immediately, and the release does nothing. If not, `press` runs when the time ends.
- A key with both gestures: a hold is the long press, and two taps are the double tap.
- Set the times in [`theme.gestures`](#theme).
- A push that wakes the deck does not start a hold.
- When the deck goes to sleep, or the configuration mode starts, a hold stops and does nothing. Its release also does nothing, and does not wake the deck.

On the deck of dan-desktop, a tap takes 70 to 120 ms. The gap of a double tap is 79 to 150 ms. A hold that you mean to do takes 729 to 1020 ms. The defaults leave a margin on each side.

### The rings

The ring on the edge of a key has three meanings:

| Ring | Meaning |
|---|---|
| It fills while you hold the key. | Continue to hold. See [Gestures](#gestures). |
| It fills after you release the key. | The fade runs. See [the camera key](#the-camera-key). |
| It laps: it goes round once a second, then starts again at the top. | tally waits. |

The rule for a fade: the key shows the dark `idle` face, with a ring in the colour of the next state. The fade to black has a red ring. A ring that laps always has the colour `running`.

The FAILED border has the width of the ring. Set the width with `theme.key.borderWidth`.

tally waits in these conditions:

- A command of a key (`press`, `longPress` or `doubleTap`) still runs 200 ms after it starts. The ring laps until the command ends. The key also shows the word RUNNING: see [What runs](#what-runs). A command that ends in less than 200 ms shows no ring, so a fast command does not flicker. A command that fails shows FAILED, as usual.
- The `atem.fade` action of a key waits for the ATEM for more than 200 ms.
- The camera starts: the power is on, and the ATEM is not connected yet.

A command does not tell its next state. Thus the wait ring of a command has these rules:

- It has the colour `running`, or else the colour of the label if that colour does not read on the face.
- It has no power mark.
- A hold or a fade has priority over it.
- The key draws it at most once in 40 ms.
- The press of a setup key, such as `audio-switch`, has the same rule. But it is almost instant, so it shows no ring.
- The switch that the headset power starts (`autoSwitch`) has no key, so it shows no ring.

### The words of a source

A source has the same words on each key and on each surface. These states need no entry in `states`:

| State | Word | Tone | What it means |
|---|---|---|---|
| `standby` | STANDBY | `dim` | It is not on, but a press can start it. This is also so for a device in deep standby, which is not on the CEC bus. |
| `running`, `warming` | RUNNING | `running` | A press runs, or the device starts. See [What runs](#what-runs). |
| `ready` | READY | `idle` | It is on, but it is not the live source. |
| `live` | LIVE | `active` | It is on, and it is the live source. |
| `failed` | FAILED | the failure face | The last press failed. The key keeps this face if it has an entry for `failed`, also `{}`. |
| `offline` | OFFLINE | `dim` | tally cannot reach it, so a press cannot work. |

- An entry changes only the fields that it gives. `"ready": { "tone": "dim" }` makes READY look like STANDBY. `"ready": { "tone": "on" }` makes it amber, as a reminder to switch a camera off.
- An entry for `default` wins over these states, but not over `running` and `warming`.
- A state of a source can mean one of these. The states `on`, `absent`, `cooling` and `none` of `cec.power` mean `ready`, `standby`, `standby` and `offline`. An entry for the state itself wins.
- A switch, such as a lamp, is not a source. Give it the words ON and OFF in `states`.

### What runs

All that runs looks the same, on each surface:

- The word is RUNNING.
- The colour is `running` in `theme.colors`.
- A dot is before the word, if `theme.key.liveDot` is on.
- A ring laps round the edge.

A key shows this when its press runs for more than 200 ms, when its state is `warming`, and while a camera starts.
A step of the work queue shows the same word, colour and ring. See [The strip](#the-strip).

These states need no entry in `states`. An entry changes only the fields that it gives. With another tone, a `warming` key has no ring.

A failure has the same amber. Its ring is closed and does not move.

### The camera key

The camera key controls a camera on a smart plug and the fade to black of its ATEM, on one key. It is a plain key on the `camera` source and actions. The `camera` object at the top of the file gives the camera of each key, by the `id` of the key. The `atem` object gives the switchers. See [The ATEM](#the-atem).

```json
{
  "keys": [
    {
      "id": "camera",
      "icon": "camera",
      "label": "Camera",
      "status": { "source": "camera", "args": ["camera"] },
      "press": { "action": "camera.toggle", "args": ["camera"] },
      "longPress": { "action": "camera.power", "args": ["camera", "off"] },
      "states": {
        "off": { "sub": "Off", "tone": "dim" },
        "unknown": { "sub": "Unknown", "tone": "dim" },
        "ready": { "tone": "on" },
        "live": { "sub": "Live", "tone": "active" },
        "ftb": { "icon": "camera-off", "sub": "FTB", "tone": "alert", "blink": true },
        "fading": { "sub": "Fading", "tone": "idle" }
      }
    }
  ],
  "atem": { "switchers": { "studio": { "host": "10.0.0.227" } } },
  "camera": {
    "camera": {
      "atem": "studio",
      "device": "ATEM Mini Pro",
      "power": {
        "on": ["studio", "video", "on"],
        "off": ["studio", "video", "off"],
        "status": ["studio", "video", "status"],
        "every": "30s"
      }
    }
  }
}
```

With Nix, in `services.tally.settings`:

```nix
{
  keys = [{
    id = "camera";
    icon = "camera";
    label = "Camera";
    status = { source = "camera"; args = [ "camera" ]; };
    press = { action = "camera.toggle"; args = [ "camera" ]; };
    longPress = { action = "camera.power"; args = [ "camera" "off" ]; };
    states.ftb = { icon = "camera-off"; sub = "FTB"; tone = "alert"; blink = true; };
    # and the other states, as in the JSON
  }];
  atem.switchers.studio.host = "10.0.0.227";
  camera.camera = {
    atem = "studio";
    device = "ATEM Mini Pro";
    power = {
      on = [ "studio" "video" "on" ];
      off = [ "studio" "video" "off" ];
      status = [ "studio" "video" "status" ];
    };
  };
}
```

Each name in the `camera` object is the `id` of a key. That key must have `"status": {"source": "camera", "args": [<id>]}`. If it does not, `tally check` fails.

The fields of a camera in the `camera` object:

| Field | Default | What it does |
|---|---|---|
| `atem` | | The name of the switcher in the `atem` object. Necessary. If the `atem` object does not have the name, `tally check` fails. |
| `power.on`, `power.off` | | The commands that turn the power on and off. Necessary. They run with the `exec` action. |
| `power.status` | | The command that tells the power. It prints `on` or `off` on its first line. Other output, or a failure, means that tally does not know the power. Necessary. |
| `power.every` | `"30s"` | The time between two runs of `power.status`. |
| `device` | none | A part of the V4L2 name of the camera, as `/sys/class/video4linux/*/name` gives it. Upper and lower case are the same. With it, the key shows which program uses the camera. |

The `states` of the key give the faces. A state that the key does not name has the face of the key itself. The states of the `camera` source:

| State | When | Face on Dan's desk |
|---|---|---|
| `off` | The power status says off. | dim, OFF |
| `unknown` | tally does not know the power, and the ATEM is not connected. | dim, UNKNOWN |
| `starting` | The power is on, and the ATEM is not connected yet. | RUNNING: see [What runs](#what-runs) |
| `ready` | The ATEM is connected, and no program uses the camera. | amber (`on`), READY |
| `live` | A program uses the camera. | green (`active`), the name of the program |
| `ftb` | The output of the ATEM is black. | red (`alert`), camera with a line through it, FTB, blinks |
| `fading` | A fade runs, or tally waits for it after a tap. | dark (`idle`), FADING, the icon of the target state, a ring in the colour of the target state |

The fields of the state:

| Field | What it is |
|---|---|
| `base` | The state without the fade: `off`, `unknown`, `starting`, `ready`, `live` or `ftb`. |
| `power` | `on`, `off` or `unknown`. |
| `atem` | The state of the switcher: see [The ATEM](#the-atem). |
| `use`, `app` | `use` is `on` while a program uses the camera. `app` is the name of the program. |
| `target`, `progress` | While `fading`: the state at the end of the fade, and the part of the fade that is complete, 0 to 1. |
| `failed` | `true` while the key shows FAILED after a fade. |

In the state `live`, the state word is the name of the program, for example ZOOM. If the name is too wide or tally does not know it, the word is the `sub` of the state. The mic key with `recording` has the same rule.

The actions:

| Action | What it does |
|---|---|
| `camera.toggle` | The tap. Its argument is the `id` of the key. |
| `camera.power` | Turns the power on or off. Its arguments are the `id` of the key, then `on` or `off`. |

What a press does:

- Power off, or not known: a tap turns the power on, immediately when you push the key. In these states, the key has no long press and no double tap.
- Starting: a tap does nothing. A long press turns the power off.
- Ready, live or FTB: a tap toggles fade to black with `atem.fade`, when you release the key. A long press turns the power off.
- While you hold the key, the ring shows (see [Gestures](#gestures)), with a power mark in the top-right corner. The face is the face of the state without the fade. The word is first HOLD, then OFF? at half the ring. When the power goes off, the word is OFF, with the camera with a line through it.
- While a fade runs, a tap does nothing.

How the key shows a fade:

- When you release the tap, the key shows `fading` immediately. It does not wait for the ATEM.
- On the way to black, the target state is `ftb`. On the way back, it is `live` if a program uses the camera, or else `ready`.
- The ring has the colour of the tone of the target state: red to black, amber to READY, green to LIVE. It has no power mark and no HOLD or OFF? words.
- The ring follows the `progress` of the [`atem` source](#the-atem).
- If no fade starts in 1 s after the tap, the key shows FAILED for 1.5 s. Then it shows the real state.
- After the fade, the key shows FTB, READY or LIVE.
- The `fading` state sets the face. If it has no `icon`, the face has the icon of the target state. The ring colour always comes from the `tone` of the target state.

How tally follows the power:

- tally runs `power.status` when the key starts, and then every `power.every`.
- After a power command, the key shows the new power immediately. tally runs `power.status` immediately, and again after 3 s and 10 s.
- When the ATEM connects, the power is on. When the ATEM goes offline, tally runs `power.status` again.
- The power status has priority over the ATEM. After a power off, the ATEM tells that it is gone only some seconds later.
- A power command that fails shows FAILED on the key for 1.5 s.

How tally finds the program that uses the camera:

- Through PipeWire: a program links to the `Video/Source` node of the camera. tally follows the PipeWire graph with `pw-dump --monitor`, so it gets an event at each change. The name is the `application.name` of the node or client of the program. `pw-dump` must be on the PATH. If it is not, tally writes one line to the journal and uses only the second method.
- Through PipeWire, a program from a portal, such as a Flatpak or GNOME Camera, has an app id, for example `org.gnome.Snapshot`. PipeWire gives it on the node or client as `pipewire.access.portal.app_id`. Then the name is the `Name` of the desktop file of the app id, for example Camera. tally looks for `<app id>.desktop` in `$XDG_DATA_HOME/applications`, then in the `applications` directory of each of `$XDG_DATA_DIRS`. The first file with a `Name` wins. Without a file, the name is the `application.name`.
- Through V4L2: a program opens `/dev/videoN` itself, as Chrome and Zoom do. tally looks in `/proc/*/fd` of the processes of the user every 2 s. The name is the `comm` of the program, for example `zoom` or `chrome`. PipeWire and WirePlumber open the device for their node, so tally ignores them.
- tally looks in `/proc` only while the camera is there. A camera that is off has no `/dev/videoN`.

### The ATEM

The `atem` object at the top of the file names the Blackmagic ATEM switchers:

```json
"atem": { "switchers": { "studio": { "host": "10.0.0.227" } } }
```

- A name has letters, digits, `_`, `.` or `-`. It names the switcher in the source and the action.
- tally connects to each switcher over UDP. A switcher that is not there is `offline`. tally connects again when it comes back.
- Two commands to one switcher never run at the same time. Two switchers do not wait for each other.

The argument of the `atem` source is the name of a switcher. If there is one switcher, you can omit the argument. The name of the state is `offline`, `live`, `black` or `fading`. The fields:

| Field | What it is |
|---|---|
| `host` | The address of the switcher. |
| `switcher` | What the switcher tells: `offline`, `live`, `black` or `transition`. |
| `to` | While `fading`: `black` or `live`. |
| `progress` | While `fading`: the part of the fade that is complete, 0 to 1. Until the switcher tells that the fade runs, it laps once a second. Then it follows the frames of the fade. If the switcher does not tell the length of the fade, it laps. |

- A fade from the FTB button of the ATEM is also `fading`. The direction comes from the state before the fade.
- While `fading`, the state changes at most once in 40 ms.

The action `atem.fade` toggles fade to black on mix effect 1. Its argument is the name of the switcher, as for the source. The action has these rules:

- It ends when the fade starts.
- If the switcher is offline, it fails immediately and shows no fade.
- It also fails if no fade starts in 1 s. The 1 s starts when no other command to the switcher runs.
- While a fade runs, it does nothing.

A fade-to-black key:

```json
{
  "icon": "fade-to-black",
  "label": "Fade to black",
  "status": { "source": "atem" },
  "press": { "action": "atem.fade" },
  "states": {
    "offline": { "sub": "Offline", "tone": "dim" },
    "live": { "sub": "Live", "tone": "idle" },
    "black": { "sub": "Black", "tone": "alert" },
    "fading": { "sub": "Fading", "tone": "running" }
  }
}
```

### The media key

The media key is a plain key on the `media` source:

```json
{
  "id": "media",
  "press": ["playerctl", "--player", "playerctld", "play-pause"],
  "status": { "source": "media" },
  "refresh": ["media"],
  "label": "{source}",
  "image": "{art}",
  "states": {
    "playing": { "icon": "pause", "sub": "Playing" },
    "paused": { "icon": "play", "sub": "Paused" },
    "stopped": { "icon": "play", "sub": "Stopped" },
    "none": { "icon": "play", "label": "Media", "sub": "No player", "tone": "dim" }
  }
}
```

- The label is the field `source`: the site of the URL of the track, for example SPOTIFY or YOUTUBE. If there is no site, it is the name of the player. The now-playing panel shows the same `source`.
- The icon is pause while the player plays, and play while it is paused or stopped.
- With no player, the key shows MEDIA and NO PLAYER, dim.
- The cover fills the face, under a black layer, and the words are light on it. Until the cover is there, or if there is no cover, the key shows the plain face. To show no cover, omit `image`.

tally gets each image in the background, with a timeout of 10 s. It keeps 16 images in memory and 200 in `$XDG_CACHE_HOME/tally/art`. It accepts only `https://` and `file://` URLs. It accepts only a JPEG or a PNG of 2 MB or less, by the first bytes of the file.

### The `media` source

`{"source": "media"}` reads the player through MPRIS on the session bus. It runs no command. playerctld follows the player that was active last, and tally reads it. "playerctld" never shows as a player.

The name of the state is `playing`, `paused`, `stopped` or `none`. `none` means no player. The fields:

| Field | What it is |
|---|---|
| `player` | The name of the player, for example `spotify`. |
| `url` | The URL of the track. |
| `source` | The site of the URL, by `hosts`. If there is no site, the player. If there is no player, `Media`. |
| `title`, `artist`, `album` | The track. |
| `art` | The URL of the cover. |
| `position` | The position in seconds. |
| `length` | The length in seconds, if the player gives it. |

If the player does not give a field, the state does not have it.

The `media` object at the top of the file names more sites, by host:

```json
"media": { "hosts": { "example.org": "Example" } }
```

The default hosts give names to YouTube, YouTube Music, Spotify, SoundCloud, Twitch, Vimeo, Netflix and the BBC. Your own host replaces a default host with the same name.

Your own command can give the same state. It prints `playing`, then `title=...`, `artist=...`, `position=...`, `length=...` and the other fields.

### The `display` source

`{"source": "display"}` tells the power of the monitors. It runs no command. The name of the state is one of these:

- `on`: the monitors are on.
- `off`: the monitors are off.
- `none`: tally cannot know. There is no session bus, or the desktop is not GNOME.

The state has no fields. `none` is not a failure. tally writes one line to the journal, and tries again with no more lines. The `display` trigger fires at each change.

tally reads the `PowerSaveMode` of `org.gnome.Mutter.DisplayConfig` on the session bus. It does not poll. tally connects to the bus only if the config uses the source or the trigger.

### The `audio` section

The audio module speaks to the sound server with the PulseAudio protocol. The pulse server of PipeWire also speaks it. The module keeps one connection for each thing that it follows. It gets an event at each change, and does not poll. It gives:

| Name | What it is |
|---|---|
| the trigger `"audio"` | An output (sink), an input (source), a card or a default changes. See [Triggers](#triggers). |
| `{"source": "audio.recording"}` | The state `on` while a program records, or else `off`. The field `app` is the name of the program, if it has one. |
| `{"source": "audio.needs", "args": ["vocaster_hostmic", "alsa_input..."]}` | The args are pairs: a default input, and the input that must be there while it is the default. The state is `missing`, with the field `input`, while that input is not there. If not, it is `ok`. Without a connection to the sound server, it is the default state. |
| the actions `audio.mute-input` and `audio.unmute-input` | See [Actions](#actions). A system with no sound server does not have them. |

The `audio` object at the top of the file names keys by their `id`:

```json
"audio": {
  "recording": ["mic"],
  "needs": {
    "mic": { "vocaster_hostmic": "alsa_input.usb-Focusrite_Vocaster_Two_USB_VBM3HRF2A0296E-00.pro-input-0" }
  }
}
```

- `recording`: a list of keys. Each key tells which program records. See [The programs that record](#the-programs-that-record).
- `needs`: a map from a key to its inputs. See [A mic that is not there](#a-mic-that-is-not-there).

`tally check` fails if an id is not the id of a key with a `status`. A dial, or a key with a `kind`, cannot be in the section.

### The programs that record

Put the id of the mic key in `recording`. The status of the key still gives the state `live` or `muted`. While the key shows its `live` state, tally adds what records:

- A program records: green (tone `active`), with the name of the program as the state word, for example FIREFOX or SLACK. The name is the `application.name` of the record stream, as the sound server gives it. If the stream has no name, the name is the `application.name` of the client of the stream. If neither has a name, or the name is too wide for the key, the word is LIVE.
- A program from a portal, such as a Flatpak or GNOME Camera, has an app id, for example `org.gnome.Snapshot`. The sound server gives it on the client of the stream as `pipewire.access.portal.app_id`. Then the name is the `Name` of the desktop file of the app id, for example Camera. tally looks for `<app id>.desktop` in `$XDG_DATA_HOME/applications`, then in the `applications` directory of each of `$XDG_DATA_DIRS`. The first file with a `Name` wins. Without a file, the name is the `application.name`.
- No program records: grey (tone `idle`), with the word READY.

The other states, such as `muted`, show as the config gives them. A key that is not in the list works as usual.

tally uses the rule of the mic indicator of GNOME Shell, so the deck and the top bar agree:

- A program records when a source that is not a monitor runs, and a record stream is there.
- tally ignores the streams of `org.gnome.VolumeControl` and `org.PulseAudio.pavucontrol`.
- The name comes from a stream of the default source, if there is one. An uncorked stream has priority over a corked stream.

### A mic that is not there

A virtual input can stay when its device goes. For example, a loopback source reads the channel of a USB interface. When the interface is off or unplugged, the loopback source is still there. The mic key then shows a mic that sends no sound.

Give the mic key an entry in `needs`. Each entry of the key maps the name of a default input to the name of the input that must be there:

```json
"audio": {
  "needs": {
    "mic": { "vocaster_hostmic": "alsa_input.usb-Focusrite_Vocaster_Two_USB_VBM3HRF2A0296E-00.pro-input-0" }
  }
}
```

The names are the node names, as `pactl list short sources` prints them. While the default input is `vocaster_hostmic` and the other input is not there, the key shows NO MIC. It is dim, with the mic with a line through it. A program that records from the virtual input does not make it green. When the device comes back, the key shows its status again.

- An entry applies only while its input is the default. With a different default input, the key works as usual.
- The headset faces of the mic key have priority. See [Headset](#headset).
- tally gets an event when an input comes or goes, or when the default changes. Without a connection to the sound server, the key shows its status.
- tally writes one line to the journal when the input goes, and one when it comes back.

### Triggers

| Trigger | When it fires |
|---|---|
| `"audio"` | An output (sink), an input (source), a card or a default changes in PulseAudio or PipeWire. tally keeps one connection to the sound server for all keys, with the PulseAudio protocol. A burst of changes is one event, 50 ms after the last change. |
| `"media"` | The last active media player starts, pauses, stops or changes track. tally gets the MPRIS signals of playerctld on the session bus. |
| `"display"` | The monitors go on or off. See [The `display` source](#the-display-source). |
| `{"interval": 30}` | Every 30 seconds. |
| `{"follow": ["cmd", "arg"]}` | Each line that the command prints. If the command ends, tally starts it again. |

### Dials

| Field | What it does |
|---|---|
| `id` | The name of the dial in the journal, as for keys. |
| `turn` | The [action](#actions) for a turn. `{direction}` becomes a word from `directions`. `{step}` becomes `step` × the number of ticks. Its output is the new state of the dial. |
| `directions` | The words for `{direction}`. The default is `{"left": "down", "right": "up"}`. |
| `step` | The amount for one tick. The default is 1. |
| `press` | The action for a press of the dial, or a tap on its panel. Dial 1 and dial 4 run it when you release the dial, so that their [chord](#configuration-mode) runs no command. The other dials run it when you push them. A tap runs it immediately. |
| `status` | The [status](#states) that gives the state. Its fields go to the panel. |
| `refresh` | Triggers, as for keys. |
| `panel` | What the panel shows. |

The panels:

- `{"kind": "level", "label": "Volume"}`: a label, a large percentage and a bar. Add `"badge": true` to show LIVE next to the bar. It reads the field `level`, from 0 to 100. The name `muted`, or a field `muted=true`, makes the bar red and shows MUTED. `color` changes the colour of the bar.
- `{"kind": "balance", "left": "Music", "right": "Voices"}`: two sides on one track. It reads the field `position`, from -100 to 100. Above 0, the right side goes down to 100 − position %. Below 0, the left side goes down to 100 + position %. The marker moves to the louder side, and the fill goes from the centre to the marker. The fill has the colour of that side. `leftColor` and `rightColor` change the colours of the sides.
- `{"kind": "now-playing"}`: the source, the title, the artist and a progress bar. The bar moves once a second while the player plays. Paused shows a PAUSED tag. Use `"status": {"source": "media"}`. It reads the state of [the `media` source](#the-media-source): the name, and the fields `source`, `title`, `artist`, `position` and `length`.
- `{"kind": "text", "label": "Inputs", "text": "Back", "hint": "Push for the inputs"}`: fixed text. `label` is the caption on top, `text` is large, and `hint` is small below it. All three are optional. Use it to show what a push of the dial does.
- `{"kind": "blank"}`, or no panel: nothing.

### List dials

A list dial shows a list of items from a source. A turn moves a cursor over the items. A press runs an action with the item at the cursor. For example, this dial selects the input of a Denon receiver:

```json
{
  "list": {
    "source": "denon.inputs",
    "label": "Input",
    "value": "code",
    "select": { "action": "denon.input", "args": ["{value}"] }
  }
}
```

| Field of `list` | Default | What it does |
|---|---|---|
| `source` | | The source of the items: a source name, or any form of a status. Necessary. |
| `select` | | The [action](#actions) of a press. `{value}`, `{item}` and `{index}` become the value, the text and the place of the item at the cursor. Necessary. |
| `label` | | The caption of the panel. |
| `item` | `label` | The name of the fields that give the text of each item. |
| `value` | `value` | The name of the fields that give the value of each item. |
| `current` | `index` | The name of the field that gives the place of the item now. |
| `live` | | An object from the value of an item to a status. A dot marks each item whose status shows the state `live`. Then the dot does not mark the item now. |

A source gives a list in this form. All sources of tally that give a list use it:

- `count`: the number of items.
- `<item>.<i>` and `<value>.<i>`: the text and the value of item `i`. `i` starts at 0. An item with no text shows its value.
- `<current>`: the place of the item now, for example the input that is live. A list with no such field has no item now.

The panel shows the caption and the place of the cursor, such as `3/6`. It shows the item at the cursor in large text, with the items before and after it. A green dot marks the item now. A bar marks the cursor: green on the item now, amber on another item. Then a press selects that item.

With `live`, the dot marks the live items, and the bar still marks the item now. For example, the receiver can have the Sky input while the Sky puck is asleep. Then the Sky item has the green bar, but no dot:

```json
"live": {
  "SAT/CBL": { "source": "key", "args": ["Sky"] },
  "BD": { "source": "key", "args": ["Blu-ray"] }
}
```

The cursor stops at the first and the last item. After `theme.list.idleMs` with no turn, the cursor goes back to the item now. While the cursor rests, it follows the item now.

A list dial has no `turn`, `press`, `status`, `panel`, `directions` or `step`. It can have `id` and `refresh`.

### Pages

A page is a set of keys and dials. It shows in place of some keys and dials of the config. The keys and dials of the config are the page `base`.

```json
"pages": {
  "sky": {
    "when": { "source": { "source": "denon.live", "args": ["SAT/CBL"] }, "state": "live" },
    "keys": [
      { "label": "Back", "press": { "action": "ir.send", "args": ["sky", "back"] } },
      { "label": "Up", "press": { "action": "ir.send", "args": ["sky", "up"] } }
    ],
    "dials": [null, null, null, { "panel": { "kind": "blank" }, "press": { "action": "page.show", "args": ["base"] } }]
  }
}
```

| Field of a page | What it does |
|---|---|
| `keys` | Up to 8 keys, as in the config. `null` shows the key of the config in that place. Use `{}` for an empty key. |
| `dials` | Up to 4 dials, as in the config. `null` shows the dial of the config in that place. |
| `when` | `{"source": ..., "state": ...}`: the page shows while the source has the state. The source is a source name, or any form of a status. |

The id of a page is letters, digits, `_`, `.` or `-`. `base` is not a correct id. The ids of all keys and dials of all pages are unique.

These events change the page. The last event wins:

- The source of a `when` gets the state: its page shows.
- The source of a `when` leaves the state: if its page shows, the page of another `when` that holds shows. If no `when` holds, `base` shows.
- The action `page.show` with the id of a page, for example `{"action": "page.show", "args": ["sky"]}`. `base` is a correct id.
- The action `page.back`: the page before the last `page.show` shows. A page whose `when` no longer holds does not show again: `page.back` goes to the page before it. With no such page, the page of a `when` that holds shows, else `base`. `page.back` goes back through 16 pages at most.

The source `page` gives the page that shows: the state is its id, or `base`.

All keys and dials of all pages run their status from the start. When the page changes, the keys and dials of the new page show their state at once. Only the keys and dials of the page that shows take input. A hold of a key stops with no action when the page changes.

The chord of the [configuration mode](#configuration-mode) works on all pages. `tally render` writes the files of each page with the prefix `page-<id>-`, and `page-<id>-deck.png`.

### Deck brightness

The action `deck.brightness` sets the brightness of the deck:

| Argument | What it does |
|---|---|
| `+N` or `-N` | Adds N to the brightness, or subtracts N. The brightness stays from 0 to 100. |
| a number | Sets the brightness, from 0 to 100. |
| `toggle` | Sets the dim level (10, or a second argument). If the brightness is the dim level or less, it sets the brightness before the last dim again. |

The source `deck.brightness` gives the state `on` with the field `level`. A level panel shows it. This dial sets the brightness:

```json
{
  "panel": { "kind": "level", "label": "Brightness" },
  "status": { "source": "deck.brightness" },
  "directions": { "left": "-", "right": "+" },
  "step": 5,
  "turn": { "action": "deck.brightness", "args": ["{direction}{step}"] },
  "press": { "action": "deck.brightness", "args": ["toggle", "10"] }
}
```

tally saves the brightness 1 s after the last change, and when it stops. It saves it as the configuration mode saves its values. See [Where tally saves the values](#where-tally-saves-the-values). The sleep does not change the brightness: the deck is dark while it sleeps, and it comes on with the brightness.

While the configuration mode shows, the mode controls the brightness. The action `deck.brightness` then only records the new brightness. The brightness changes when the mode ends. If you change the brightness in the mode and save it, your brightness stays.

### The strip

The strip can show one view over the four panels for a short time. The view is the work queue: the tasks of a press of a key (`press`, `longPress` or `doubleTap`), of a dial, or the select of a list dial. A turn shows no view. Only a composite action shows a view: an `all` or a `then` with two steps or more, or an `if`. A single action that fails shows the warn face of its key, as before.

- **Progress.** While a composite press runs, the strip shows the work queue: a block for each task: the tasks that wait, then those that run, then those that ended. All of them go `theme.strip.holdMs` after the press ends well.
- **Failure.** The block of the step that failed shows why: the last line of its error output. The journal has the full text. The work queue and the mark of the key stay until a new press with more than one step, or until the source of the key becomes live. With no `progress`, the work queue shows only after a failure.

A touch, a push or a turn of a dial removes the view. The view comes back after `theme.strip.holdMs`, but a touch or a push closes a failure for good. A new press with a queue stops the press of the old queue. See "The work queue" in [`docs/modules/strip.md`](docs/modules/strip.md).

The marks of the steps: a green dot is done, an amber dot failed, and a grey ring waits. A step that runs has the ring and the colour of all that runs: see [What runs](#what-runs).

```json
"theme": { "strip": { "errors": true, "progress": true, "failMs": 120000 } }
```

| Field of `theme.strip` | Default | What it does |
|---|---|---|
| `errors` | `true` | Shows the work queue after a press fails, also with no `progress`. |
| `progress` | `false` | Shows the work queue while a press runs. |
| `holdMs` | `2000` | The hold time of the strip, in milliseconds: 500 to 60000. A big view closes this time after the last turn, if its dial gives no `holdMs`. The work queue goes this time after a good end. |
| `failMs` | `120000` | The longest time that the state `failed` of a key stays after a press with no work queue, such as a single action, in milliseconds: 5000 to 600000. The next input clears it first. |

The configuration mode removes the view. The chord works while the view shows: the first push removes the view and also starts the chord.

### Theme

The `theme` object selects a preset. It also changes these values for all keys and all panels:

- the sizes, the spaces and the font weights
- the blink rate
- the times of the gestures
- the time of the cursor of a list dial
- the views over the strip
- the colours.

A key or a panel cannot have its own theme. All fields are optional. A field that is not there keeps its default. Thus a config with no `theme` draws the design with no changes.

```json
"theme": {
  "key": { "labelSize": 22, "cornerRadius": 7 },
  "panel": { "padY": 16, "nowPlaying": { "titleSize": 21 } }
}
```

#### Presets

A preset is a set of colours for the tones and the strip, and a live style. `theme.preset` selects it. The default is `native`.

```json
"theme": { "preset": "night", "colors": { "on": "#C9661F" } }
```

| Preset | Look |
|---|---|
| `native` | The design: the tone fills the key. |
| `night` | Night ink, for a dark room. The keys are almost black, with no fills. A lit key has an amber outline and amber words. A key that is on has amber corners and amber words. The strip is amber on black. All colours are warm. |
| `colours` | Source colours. The design, and each key can have its own `accent`. See below. |

The `colours` preset uses the `accent` of each key:

- A lit key (`active`) fills with its accent.
- A key that is on (`on`, `live`) shows a bar of its accent along its top edge. Its icon and its state word are in the accent.
- An idle key (`idle`, `running`) shows its icon in its accent.
- A faded key (`dim`) shows a small quantity of its accent in its icon.
- A key with no accent keeps the colours of its tone.

The other fields of `theme` apply on top of the preset. A colour in `theme.colors` replaces the colour of the preset. A colour that is the same as the colour of the preset follows the preset when the preset changes. The `color`, `leftColor` and `rightColor` of a dial panel have priority over the preset.

The lit tones are `active`, `on`, `alert` and the Bluetooth tone of the headset. `theme.key.liveStyle` sets how they show:

- `fill`: the colour of the tone fills the key. `native` and `colours` use this style.
- `outline`: the key is dark. A line of `borderWidth` along its edge, and its words, have the colour of the tone. `night` uses this style.

Without `liveStyle`, the key uses the style of the preset.

`theme.key.onStyle` sets how a key in the `on` tone shows in the outline style:

- `tone`: a line along the edge, and words in the `on` colour. `native` and `colours` use this style.
- `corners`: an L-shaped bracket at each corner, and the icon and the words, in the `active` colour, on the idle background. The key has the full colour of a lit key, but it does not look like one. `night` uses this style.

Without `onStyle`, the key uses the style of the preset. The fill style ignores `onStyle`.

`testdata/render-presets/sheet.png` shows Dan's desk with each preset, from left to right: `native`, `night`, `colours`.

#### The other fields

This theme gives the sizes of the first design (`theme.Original()`). To see the result, add it to a config and run `tally render`.

```json
"theme": {
  "key": { "iconSize": 40, "iconAloneSize": 40, "labelSize": 17, "subSize": 13, "strokeWidth": 2.25, "iconToLabel": 11, "cornerRadius": 7, "borderWidth": 3 },
  "panel": {
    "padTop": 18, "padX": 18, "padBottom": 14, "captionSize": 13, "barHeight": 6,
    "nowPlaying": { "padTop": 16, "padX": 16, "padBottom": 14, "artistSize": 15, "barHeight": 3 }
  },
  "colors": { "running": "#FF5A5F", "warn": "#FFB000" }
}
```

The sizes are in pixels of the design. A key is 120 px, also when the key area makes the face smaller: tally then scales the full face. A panel is 200 × 100 px.

`theme.key`:

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `iconSize` | 54 | 8 to 100 | The size of the icon. A label on two lines makes it smaller, to `minIconSize` at the minimum. |
| `minIconSize` | 24 | 8 to 100 | The smallest size that a label on two lines leaves for the icon. If `iconSize` is smaller, the icon stays at `iconSize`. |
| `iconAloneSize` | 72 | 8 to 100 | The size of the icon on a key with no label. A key with no state word too gets a larger icon: it also takes the room of the state word. If `iconAloneSize` is not more than `iconSize`, the icon stays at `iconSize`. |
| `labelSize` | 26 | 8 to 40 | The largest size of the label. |
| `minLabelSize` | 12 | 6 to 40 | The smallest size that tally tries for a long label, in steps of 0.5. It must not be more than `labelSize`. A word that is too wide still becomes smaller. |
| `subSize` | 17 | 6 to 40 | The size of the state word. It is never larger than the label. |
| `strokeWidth` | 2 | 0.5 to 6 | The line width of the icons, in units of the 24-unit icon grid. |
| `padX` | 8 | 0 to 30 | The space from the left and right edges of the face. The label is at most 120 − 2 × `padX` wide. |
| `padY` | 8 | 0 to 30 | The space from the top and bottom edges of the face. The icon, the label and the state word are at most 120 − 2 × `padY` high. |
| `padding` | | 0 to 30 | A short form: it sets `padX` and `padY` to one value. |
| `iconToLabel` | 8 | 0 to 40 | The space from the icon to the label. |
| `labelToSub` | 8 | 0 to 40 | The space from the label to the state word. |
| `linePitch` | 1.05 | 0.8 to 2 | The distance between the two lines of a label, in em (times the label size). |
| `letterSpacing` | 0.04 | 0 to 0.3 | The letter spacing of the label and the state word, in em. |
| `cornerRadius` | 12 | 0 to 30 | The radius of the corners of the face. |
| `borderWidth` | 5 | 1 to 10 | The width of the ring, of the FAILED border, of an outline and of the accent bar. The theme of the first design sets 3. |
| `liveStyle` | the preset's | `"fill"` or `"outline"` | How the lit tones show. See [Presets](#presets). |
| `onStyle` | the preset's | `"tone"` or `"corners"` | How the `on` tone shows in the outline style. See [Presets](#presets). |
| `liveDot` | `false` | `true` or `false` | Draws a small dot before the state word of a key. A key in the `active` tone, in the outline style, has a dot in the `level` colour of the strip. A key in the `running` tone has a dot in the colour of its word. The dot and the word are centred as one group. The size of the dot follows `subSize`. A key with no state word gets no dot. |
| `labelWeight` | 600 | 500, 600 or 700 | The font weight of the label. |
| `subWeight` | 500 | 500, 600 or 700 | The font weight of the state word. |

The icon, the label and the state word are one stack. tally puts the stack in the centre of the face, so the key has no separate top and bottom padding. To move the face, use the [key area](#calibrate-the-key-area).

The fonts in the binary are Barlow Condensed 500, 600 and 700. Thus these are the only weights. On a cover, the media key uses the next weight up, to 700 at the maximum.

`theme.panel`:

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `padTop` | 14 | 0 to 40 | The space from the top edge to the cap top of the first line of text. It applies to the level and balance panels and the panels of `tally calibrate`. |
| `padRight` | 14 | 0 to 40 | The space from the right edge of these panels. |
| `padBottom` | 14 | 0 to 40 | The space from the bar (or the bottom caption) to the bottom edge of these panels. |
| `padLeft` | 14 | 0 to 40 | The space from the left edge of these panels. |
| `padX` | | 0 to 40 | A short form: it sets `padLeft` and `padRight`. |
| `padY` | | 0 to 40 | A short form: it sets `padTop` and `padBottom`. |
| `captionSize` | 15 | 6 to 30 | The size of the captions: the labels, the badges, the source and NO PLAYER. |
| `captionWeight` | 600 | 500, 600 or 700 | The font weight of the captions. |
| `captionSpacing` | 0.08 | 0 to 0.3 | The letter spacing of the captions and of the PAUSED tag, in em. |
| `bigSize` | 30 | 8 to 60 | The size of the level figure, for example 40%. |
| `valueSize` | 22 | 8 to 50 | The size of the two balance figures. |
| `figureWeight` | 700 | 500, 600 or 700 | The font weight of the level and balance figures. |
| `captionToValue` | 6 | 0 to 40 | The space from the balance captions to the balance figures. |
| `badgeGap` | 10 | 0 to 40 | The space from the end of the level bar to the LIVE or MUTED badge. |
| `barHeight` | 8 | 1 to 20 | The height of the level and balance bars. |
| `markerSize` | 16 | 2 to 40 | The diameter of the balance marker. |
| `tickWidth` | 2 | 0 to 10 | The width of the centre line of the balance bar. |
| `tickOverhang` | 4 | 0 to 20 | The distance that the centre line goes above and below the balance bar. |
| `nowPlaying` | | | The now-playing panel. See below. |

`theme.panel.nowPlaying`:

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `padTop` | 14 | 0 to 40 | The space from the top edge to the cap top of the source. |
| `padRight` | 14 | 0 to 40 | The space from the right edge. |
| `padBottom` | 14 | 0 to 40 | The space from the progress bar to the bottom edge. |
| `padLeft` | 14 | 0 to 40 | The space from the left edge. |
| `padX` | | 0 to 40 | A short form: it sets `padLeft` and `padRight`. |
| `padY` | | 0 to 40 | A short form: it sets `padTop` and `padBottom`. |
| `titleSize` | 19 | 8 to 40 | The size of the title. |
| `titleWeight` | 700 | 500, 600 or 700 | The font weight of the title. |
| `artistSize` | 16 | 6 to 40 | The size of the artist. |
| `artistWeight` | 500 | 500, 600 or 700 | The font weight of the artist. |
| `captionToTitle` | 10 | 0 to 40 | The space from the source to the title. |
| `titleToArtist` | 7 | 0 to 40 | The space from the title to the artist. |
| `tagSize` | 11 | 6 to 30 | The size of the PAUSED or STOPPED tag. |
| `tagWeight` | 700 | 500, 600 or 700 | The font weight of the tag. |
| `tagPadX` | 5 | 0 to 20 | The space in the tag, to the left and right of the word. |
| `tagPadY` | 4 | 0 to 20 | The space in the tag, above and below the word. |
| `tagRadius` | 3 | 0 to 20 | The radius of the corners of the tag. |
| `tagGap` | 8 | 0 to 40 | The minimum space from the source to the tag. tally cuts a longer source and ends it with "…". |
| `barHeight` | 8 | 1 to 20 | The height of the progress bar. |

`theme.blink`: the rate of the states with `blink`, in milliseconds.

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `on` | 500 | 100 to 2000 | The time that a key that blinks shows the tone of its state. |
| `off` | 500 | 100 to 2000 | The time that a key that blinks shows the `idle` tone. |

`theme.gestures`: the times of the [gestures](#gestures), in milliseconds.

```json
"theme": { "gestures": { "longPress": 500, "doubleTap": 250, "holdFrom": 200 } }
```

With Nix: `theme.gestures.longPress = 600;` in `services.tally.settings`.

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `longPress` | 500 | 200 to 2000 | The time that you hold a key before its long press runs. |
| `doubleTap` | 250 | 100 to 1000 | The time that a key waits after a tap for a second tap. |
| `holdFrom` | 200 | 0 to 1950 | When the ring of a hold starts. It must be less than `longPress`. |

`theme.list`: the time of the cursor of a [list dial](#list-dials), in milliseconds.

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `idleMs` | 5000 | 500 to 60000 | The time with no turn before the cursor goes back to the item now. |

`theme.strip`: the views over the strip. See [The strip](#the-strip).

`theme.colors`: the main colours, as `#RRGGBB`. Each key tone has one main colour. tally sets the other colours of the tone. The defaults in the table are those of `native`. A preset can have different defaults.

```json
"theme": {
  "colors": { "active": "#14C8B4", "level": "#22B8E6" }
}
```

With Nix: `theme.colors.active = "#14C8B4";` in `services.tally.settings`.

| Field | Default | What it is |
|---|---|---|
| `idle` | #26282C | The background of the `idle` tone. `live` and `running` also use it. |
| `active` | #2BD46A | The background of the `active` tone. |
| `on` | #FFB000 | The background of the `on` tone. |
| `live` | #4BE08A | The state word of the `live` tone. |
| `alert` | #D61F26 | The background of the `alert` tone. |
| `dim` | #1B1C1F | The background of the `dim` tone. |
| `running` | #F0962E | What runs: the state word, the dot and the ring of a key, and the word, the mark and the ring of a step. |
| `bluetooth` | #4DA3FF | The background of the headset key on its Bluetooth link, when its setup is active. |
| `bluetoothIdle` | #183A63 | The background of the headset key on its Bluetooth link, when a different setup is active. |
| `level` | #2BD46A | The level bar and the LIVE badge. |
| `muted` | #D61F26 | The level bar and the MUTED badge of a muted level. |
| `left` | #4DA3FF | The left side of the balance (Mix) panel. |
| `right` | #FFB000 | The right side of the balance (Mix) panel. |
| `progress` | #4DA3FF | The progress bar of the now-playing panel while the player plays. |
| `track` | #26282C | The empty part of the bars. |
| `warn` | the colour `running` | A failure: the border and the word FAILED. It is also the ring of a hold and the word MUTED of a big view. |
| `batteryLow` | #FFB000 | A low battery. |
| `batteryCritical` | #FF5A5F | A very low battery. |

tally sets the ink on a background: the colour of the icon, the label and the state word. The ink has these rules:

- tally uses a dark ink or white, whichever gives the higher contrast (WCAG 2). The dark ink is a very dark colour of the same hue.
- The `idle` and `bluetoothIdle` keys keep a softer state word.
- The `dim` keys keep a faint ink.
- A colour that is the colour of the preset keeps the inks of the preset exactly.
- A `color` of a dial panel (`color`, `leftColor`, `rightColor`) has priority over `level`, `left` and `right`.

A short form and one of its long forms cannot be in the same object. For example, `padX` with `padLeft` is an error. `padX` with `padTop` is correct.

All spaces between text go from a baseline to the cap top of the next line. The level caption is on the same baseline as the level figure.

The blank panel has no sizes. The key image (120 px) and the strip (800 × 100 px, 200 px for each panel) do not change: the hardware sets them. The panels of the configuration mode keep their colours, so they stay easy to read.

`tally check` also makes sure that the parts fit:

- On a key, the icon must fit in `padX` and `padY`. These parts must fit in 120 − 2 × `padY` px: an icon of `minIconSize` (or `iconSize`, if smaller), two lines of label at `labelSize`, and a state word.
- On each panel, the text must end 2 px or more above the bar or the bottom caption. This applies to level, balance, now playing, and the panels of `tally calibrate`. No part can go out of the panel.

The panels do not measure your text: a long level caption can still touch the figure. Look at the result with `tally render`.

### Sleep

The deck sleeps while a source has a state. Its brightness is then 0, so it is dark. When the source leaves the state, the deck comes on with its brightness. With no `sleep` object, the deck never sleeps.

On GNOME, this makes the deck sleep while the monitors are off:

```json
"sleep": { "source": "display", "state": "off" }
```

Any source can be the source of the sleep, for example a command that tells the power of a projector. tally does not know the display: the `display` source gives the state. See [The `display` source](#the-display-source).

Any touch on a deck that sleeps wakes it and does nothing else. A touch is a key, a push or turn of a dial, or a touch on the strip. On GNOME, a press on the deck also wakes the monitors.

A short quiet time follows a wake by the deck. In the quiet time, input does nothing. Thus the release of the key that woke the deck does not act, and the rest of a small dial turn does not act. The quiet time has these rules:

- It lasts `quietMs` from the touch that wakes the deck.
- While a dial turns, it lasts until `quietGapMs` after the last step, but not more than `quietMaxMs` from the wake.
- A push in the quiet time also makes its release do nothing, when the release comes.
- A wake by the source has no quiet time. An example is when the mouse or the keyboard wakes the monitors.

If the configuration mode is on when the deck sleeps, the mode saves and ends.

```json
"sleep": { "source": "display", "state": "off", "quietMs": 250, "quietGapMs": 100, "quietMaxMs": 1000 }
```

| Field | Default | What it does |
|---|---|---|
| `source` | | The source to follow: a source name, such as `"display"`, or any form of a status. Necessary. |
| `state` | | The name of the state in which the deck sleeps, such as `"off"`. In all other states, the deck is awake. Necessary. |
| `quietMs` | `250` | The quiet time after a wake by the deck, in milliseconds: 0 to 5000. |
| `quietGapMs` | `100` | While a dial turns, the quiet time lasts this long after the last step: 0 to 1000. |
| `quietMaxMs` | `1000` | The longest quiet time, from the wake: `quietMs` to 10000. |

### Headset

tally reads a SteelSeries Arctis Nova 3X (USB `1038:226d`) through its USB dongle. It reads these values:

- the battery and the charge
- the mute switch of the mic
- the audio mode (2.4 GHz or Bluetooth)
- the ChatMix wheel.

tally sends status queries to the dongle. With a mix dial, it also sends `49 01`, which turns on the software ChatMix. The dongle does not save this setting. Thus tally sends it again each time it opens the dongle and each time the headset connects. tally changes no other setting of the headset.

The `headset` section at the top of the file names the keys and dials that use the headset, by their `id`:

```json
"headset": {
  "output": "headset",
  "mic": ["mic", "mic-level"],
  "mix": "mix",
  "pauseMedia": true,
  "autoSwitch": {"on": ["audio-switch", "Arctis Nova 3X"], "off": ["audio-switch", "Speakers"]}
}
```

| Field | Default | What it does |
|---|---|---|
| `output` | | The id of the key of the audio setup of the headset. The key needs a `status`. |
| `mic` | | The ids of the mic key and the mic dials. The list has a maximum of one key. A mic dial needs the mic key. It needs `output`. The mute switch of the headset works with `output` only; `mic` adds the faces and the refused presses of these keys and dials. |
| `mix` | | The id of a balance dial that the ChatMix wheel sets. The dial needs a `turn` and a balance panel. |
| `batteryLow` | `25` | At or below this percent, the battery is amber. It needs `output`. |
| `batteryCritical` | `12` | At or below this percent, the battery is red. It must not be more than `batteryLow`. It needs `output`. |
| `chat` | `"left"` | The side of the balance panel that is the chat. The other side is the game. It needs `mix`. |
| `pauseMedia` | `false` | `true`: pause the media when the headset goes to Bluetooth mode, and play it again when it comes out of it. It needs `output` and the media module. See below. |
| `autoSwitch` | | `{"on": <action>, "off": <action>}`: the actions to run when the headset becomes usable and when it turns off. An action has a form of the `press` of a key. Give one or both. See below. |

The headset also gives the `headset` source. Its state is `none` (no dongle), `off`, `on` or `bluetooth`. Its fields are `battery` (percent), `charge` (`charging`, `plugged` or `battery`), `mic` (`live` or `muted`), and `game` and `chat` (the ChatMix wheel). Each field is there when the headset told it.

tally follows the dongle only if the file has a `headset` section or uses the `headset` source. Without the dongle, the state is `none`, and tally writes nothing to the journal.

**The output key.** Its status tells if the headset is the active setup. All states except `default` mean active. The key shows:

- The headset is on: the face of the state, with a battery badge in the top-right corner. The badge shows the charge as four pips, and a bolt symbol during the charge. The percent follows the state word, as ACTIVE · 66%. At `batteryLow`, the badge and the percent are amber. At `batteryCritical`, they are red.
- Bluetooth mode: blue, with the word BLUETOOTH and the Bluetooth symbol. It is light blue when the setup is active, and dark blue when it is not. In Bluetooth mode, the mic of the dongle sends no sound, so the colour is a warning.
- The headset is off or out of range: dim, with the word OFF.
- No dongle, or no access to it: only the face of the state.

**Pause the media.** With `"pauseMedia": true`, these rules apply while the headset is the active setup:

- When the headset goes to Bluetooth mode, tally pauses the active player if it plays. It uses the action `media.pause-playing`. This is the player of playerctld, as for the media key. tally does not change the audio setup.
- The headset can come out of Bluetooth mode while it is still the active setup. Then tally plays that player again, with the action `media.resume`. It does this only if its pause still holds: the same player is the active one, and it stays paused.
- tally forgets its pause in these conditions: you play the player, another player becomes the active one, another setup becomes active, or the headset goes off. tally never plays a player that it did not pause.
- The power of the headset does not pause or play. When the headset goes off, goes out of range or comes on again, the player does not change.

tally writes one line to the journal at each pause and each return.

**Switch the setup.** With `autoSwitch`, tally runs an action when the headset turns on or off:

- When the headset becomes usable, tally runs `on`. Usable means on, linked to the dongle, and not in Bluetooth mode. tally also does this when you selected another setup manually.
- After a connect, tally waits until the headset tells its mode. A headset that comes on in Bluetooth mode does not switch. When it leaves Bluetooth mode, tally runs `on`.
- When the headset goes to Bluetooth mode, tally does not switch.
- When the headset turns off or goes out of range, tally runs `off`, in all modes. tally also does this when the device of the other setup is not there.
- tally also runs `on` when the headset is already the active setup. The action then does nothing.
- A plug or an unplug of the dongle does not switch. The state when tally starts does not switch.
- After the action, these run their status again: the keys and dials that refresh on `audio`, the output key, and the `mic` keys and dials.
- tally writes one line to the journal for each switch, with the reason. An action that fails shows FAILED on the output key.

**The mic key and the mic dial.** While the headset is the active setup, the switch on the headset has priority:

- When you mute the mic on the headset, tally also mutes the default input. The key is red, with the word HEADSET and a small headset.
- When you unmute the mic on the headset, tally also unmutes the default input. It does this also after a mute from the deck. Thus one push on the headset always makes you live.
- While the headset mutes the mic, a press of the mic key or the mic dial does nothing. The key shows the FAILED face for 1.5 s, with PRESS ON HEADSET in place of FAILED, and the headset icon.
- In Bluetooth mode, the key is blue, with the word BLUETOOTH and the Bluetooth symbol. The mic of the dongle then sends no sound.
- With the headset off, the key is dim, with the words NO MIC.

**A press of the output key.** If the dongle tells that the headset cannot play, a press does not switch the setup:

- The headset is off or out of range: the key shows the FAILED face for 1.5 s, with HEADSET OFF in place of FAILED, and the headset with a line through it.
- The headset is in Bluetooth mode: the key shows the FAILED face for 1.5 s, with BLUETOOTH in place of FAILED, and the Bluetooth symbol.
- A press that tally refuses looks like a failure: the dark face, the amber border, and the reason in amber. The reason becomes smaller to fit on one line.
- With no data from the dongle (no dongle, or no access to it), a press switches as usual. Thus a fault of the dongle does not stop the switch.

tally acts only on a change of the switch that it sees. A headset that comes on with the switch open does not unmute the input. When the headset becomes the active setup while its switch mutes the mic, tally mutes the input. With another setup active, the mic key works as usual.

tally sets the mute of `@DEFAULT_SOURCE@` with the action `audio.mute-input` or `audio.unmute-input`.

**The mix dial and the ChatMix wheel.** Put the id of a balance dial in `mix`. The dial needs a `turn` and a balance panel. To put the wheel of the headset in ChatMix mode, hold it for 2 s. The wheel then has one axis:

- At one end, the chat is off.
- In the middle, both are at 100 %.
- At the other end, the game is off.

tally sets the dial to the position of the wheel:

- The chat is the `chat` side of the panel (left by default), and the game is the other side. Thus the middle is the centre, 0. The chat at 30 % is the left side at 30 %, a position of -70.
- At each move of the wheel, tally runs the turn command one time. The step is the distance from the position on the panel to the new position. A left turn must increase the position (move the marker to the left), and a right turn must decrease it. The panel shows the new position immediately. Moves in a burst become one, as dial turns do.
- The dial still turns as usual. The next move of the wheel has priority, so the dial can jump.
- tally acts only on a move of the wheel. The position at a connect, and the position in the status of the dongle, do not move the dial. tally cannot know if the wheel is in ChatMix mode. The headset has no command to set the wheel, so the dial cannot move the wheel.

**Access.** The hidraw nodes of the dongle belong to root. Give them to the user at the seat with a udev rule. On NixOS:

```nix
services.udev.extraRules = ''
  SUBSYSTEM=="hidraw", ATTRS{idVendor}=="1038", ATTRS{idProduct}=="226d", TAG+="uaccess"
'';
```

The rule must come before `73-seat-late.rules`, so the priority of its file must be 70 or less. NixOS puts `extraRules` in `99-local.rules`, which is too late. Do these steps:

1. Use a package with a rules file, for example `lib/udev/rules.d/70-arctis.rules`.
2. Put the package in `services.udev.packages`.
3. After the change, unplug the dongle and plug it in again.

Without access, tally writes one line to the journal and continues. The headset faces then do not show.

### Moved in version 2

Version 2 changed these fields. `tally check` tells the new form of each field, as `moved; use ...`.

| Version 1 | Version 2 |
|---|---|
| no `version` | `"version": 2` |
| `"kind": "command"` | no `kind`: it is the plain key |
| `"kind": "media"` | a plain key with `"status": {"source": "media"}`, `"image": "{art}"` and a state for each of `playing`, `paused`, `stopped` and `none`. See [The media key](#the-media-key). |
| `"status": "media"` | `"status": {"source": "media"}` |
| `"art": true` | `"image": "{art}"` |
| `"artOverlay": 0.55` | `"imageOverlay": 0.55` |
| `"hosts"` on a media key or a now-playing panel | `"media": {"hosts": ...}` at the top of the file |
| the trigger `"player"` | `"media"` |
| `{1}`, `{2}` in a face | a named field, such as `{level}`: the status prints `level=16` on a line of its own |
| a status that prints `live 16` | `live`, then `level=16` |
| a balance status that prints `-20` | `position=-20` |
| a now-playing status that prints a line of tab-separated fields | the name and the fields of [the `media` source](#the-media-source) |
| `"sleep": {"enabled": true}` | `"sleep": {"source": "display", "state": "off"}` |
| no `sleep`: the deck slept with the display | `"sleep": {"source": "display", "state": "off"}`. `tally check` cannot find this one: a file with no `sleep` is correct, and its deck never sleeps. |
| `"sleep": {"enabled": false}` | no `sleep` |
| `"recording": true` on a key | `"audio": {"recording": [<the key's id>]}`. See [The `audio` section](#the-audio-section). |
| `"needs": {...}` on a key | `"audio": {"needs": {<the key's id>: {...}}}` |
| `"kind": "atem-fade-to-black"` | a plain key with `"status": {"source": "atem"}` and `"press": {"action": "atem.fade"}`. See [The ATEM](#the-atem). |
| `"kind": "camera"` | a plain key with an `id`, the `camera` source and actions, and the camera of the key in the `camera` object. See [The camera key](#the-camera-key). |
| `"host"` on a key | `"atem": {"switchers": {"<name>": {"host": ...}}}` at the top of the file |
| `"power"` and `"device"` on a key | the entry of the key in the `camera` object |
| `"power": {"refresh": [{"interval": 30}]}` | `"power": {"every": "30s"}` |
| `"headset": {"role": "output", ...}` on a key | `"headset": {"output": <the key's id>, ...}` at the top of the file, with `pauseMedia`, `autoSwitch`, `batteryLow` and `batteryCritical`. See [Headset](#headset). |
| `"headset": {"role": "mic"}` on a key or a dial | `"headset": {"mic": [<the ids>]}` |
| `"headset": {"role": "mix", "chat": ...}` on a dial | `"headset": {"mix": <the dial's id>, "chat": ...}` |
| any other `kind` | not there: a key has no `kind` |

## Configuration mode

In the configuration mode, you tune these values on the deck: the theme (also its preset and its colours), the key area and the brightness. The keys show your real faces, and they change when you turn a dial.

In this section, the dials have the numbers 1 to 4, from left to right.

### Enter and leave

- To enter, push dial 1 and dial 4 together. Push the second dial less than 0.4 s after the first.
- To save and leave, push dial 1 and dial 4 together again, and release them.
- To discard the changes of this session and leave, hold dial 1 and dial 4 for 2 s.
- With no input for 2 minutes, tally saves and leaves.
- When the deck goes away, or tally stops, tally saves and leaves.

Dial 1 and dial 4 run their `press` command when you release them, not when you push them. Thus the chord does not mute the mic or pause the music. A tap on the panel still acts immediately.

In the mode, no command of the config runs. The keys do not run their commands.

### The controls

The strip shows one level of the menu above each dial:

| Dial | Panel | Turn | Press |
|---|---|---|---|
| 1 | SETTINGS: the sections | Selects the section | Goes to the next section |
| 2 | The settings of the section | Selects the setting | Goes to the next setting |
| 3 | The value | Changes the value | Resets a number or a colour to the config's value; selects the next value of a choice |
| 4 | A sample panel | Selects Level, Mix or Now playing | Goes to the next sample |

In the Colours section, dial 3 and dial 4 do different things. See [Colours](#colours).

- A turn stops at the first and the last item, and at the bounds of a value. It does not wrap. The only exception is the hue in the Colours section.
- A press goes to the next item, and wraps from the last to the first.
- An amber dot marks a setting, or a section, with a value that is not the value of the config.
- If the value is different, panel 3 shows "was" and the value of the config. The tick on the bar is the value of the config.
- tally refuses a value that is out of bounds, or that makes the parts not fit. The value stays at the last good value. Panel 3 shows the reason in amber for 1.5 s.
- A tap on a panel is the same as a press of its dial.

The sections:

- **Theme**: Preset, Live style and On style.
  - Preset selects `native` (Native), `night` (Night ink) or `colours` (Colours). The keys and the strip change immediately.
  - Live style is Fill or Outline. On style is Tone or Corners.
  - When you change the preset, a live style or an on style that you did not set follows the preset.
  - This section is first, so dial 3 changes the preset when the mode starts.
- **Keys**: Zoom, then every value of `theme.key`. Zoom changes these values together, from 70 % to 140 %: the icon size, the label sizes, the state word size and the spaces between them. Zoom starts at 100 % each time. tally saves the values that it sets, not the zoom.
- **Panels**: every value of `theme.panel`.
- **Now playing**: every value of `theme.panel.nowPlaying`.
- **Blink**: On time and Off time, the values of `theme.blink`. The keys that blink continue to blink in the mode, so you see the new rate immediately. With Test pattern on, no key blinks.
- **Gestures**: Long press, Double tap and Ring from, the values of `theme.gestures`. The keys do not run commands in the mode, so the new times apply when the mode ends.
- **Key area**: the inset, offset x and offset y, and Test pattern. With Test pattern on, the keys show the test pattern of `tally calibrate` in the key area. Panel 4 shows the panel test pattern: the bands at the edges, the level and balance padding in white, and the now-playing padding in blue.
- **Colours**: every value of `theme.colors`, in the order of the table. See [Colours](#colours).
- **Deck**: Brightness, Compare and Reset all. Compare shows the values of the config (Nix) or your edited values. Reset all sets every value back to the value of the config.

### Colours

In the Colours section, dial 2 selects the colour: a key tone or a colour of the strip. Each row shows a chip of the colour.

| Dial | Panel | Turn | Press |
|---|---|---|---|
| 3 | PALETTE: Nix, 18 swatches and Custom, with chips | Selects the colour. It stops at the ends. | Resets the colour to the config's value (Nix) |
| 4 | TUNE: a sample band, then bars for H, S and L | Changes one channel and makes the colour Custom | Selects the next channel: H, S, L, then H again |

- The palette is Green, Light green, Teal, Cyan, Blue, Navy, Indigo, Violet, Magenta, Red, Coral, Orange, Amber, Yellow, White, Grey, Graphite and Black.
- Custom is the last colour that dial 4 made. Before you tune with dial 4, Custom is the colour at the start of the mode. For example, Custom of Active starts at its green. To tune from there, select Custom and turn dial 4.
- One tick changes the hue by 2°, and the saturation or the lightness by 1 %. The hue wraps from 359° to 0°. The saturation and the lightness stop at 0 % and 100 %.
- The channel that a turn changes is in amber.
- The sample band shows a small copy of what uses the colour: a key in the tone, or the bar of the strip. It also shows the contrast ratio, for example 8.6:1.
- For a key tone, the tag shows the ink that tally set: INK DARK or INK LIGHT. For other colours, the tag shows the colour as `#RRGGBB`.
- The keys show a change immediately.

### Compare with the config

To compare your edits with the config, hold a key. While a key is down, the deck shows the values of the config: the faces and their colours, the key area, the brightness and the sample panel. Release the key to see your edits again.

To compare with no hands, use Compare in the Deck section. While the deck shows the values of the config, the panels show an amber NIX tag. A change of a different setting first goes back to your edits. Compare never changes a value.

### Where tally saves the values

tally saves only the values that are not the values of the config. It writes them to `$XDG_STATE_HOME/tally/theme.json` (by default `~/.local/state/tally/theme.json`), in the shape of the config. It writes a changed preset by its name, with the colours and the live style that the preset does not give. At start, tally reads this file on top of the config, with the same checks. If the file is not correct, tally writes one line to the log and ignores the file.

To keep the values in your config:

1. Run `tally theme --config FILE`. It prints the saved values as JSON.
2. Copy the values into your config. With Nix, copy them into `services.tally.settings`.
3. Run `tally theme --reset` to remove the file.

## Example: Dan's desk

This is the layout of the deck on dan-desktop, in [`examples/desk.json`](examples/desk.json). The file `hosts/dan-desktop/stream-deck.nix` of nix-config writes it. Its commands are small scripts on that machine. The top row is the sound and the camera. The bottom row is the media keys. The dials go from the mic to the music, so the music side of the mix is next to the track that plays.

| Key | Press | Shows |
|---|---|---|
| 0 Mic | `deck-audio source toggle` | LIVE (green word), or MUTED (red). It is a [headset](#headset) mic key. It shows [the programs that record](#the-programs-that-record), and NO MIC when [the Vocaster is not there](#a-mic-that-is-not-there). |
| 1 Speakers | `deck-setup-press Speakers` | ACTIVE (green) when `deck-output-status` prints `Speakers live`, MUTED (red) for `Speakers muted`, or else READY |
| 2 Headset | `deck-setup-press "Arctis Nova 3X"` | the same, for `Arctis Nova 3X`. It is the output key of the headset: its power switches the setup, and it pauses the player. |
| 3 Camera | a [camera key](#the-camera-key): `studio video on\|off`, and the ATEM `studio` at 10.0.0.227 | OFF, READY, LIVE or FTB, from `studio video status` every 30 s, the ATEM, and the programs that use the ATEM Mini Pro camera |
| 4 Previous | `playerctl --player playerctld previous` | |
| 5 Media | `playerctl --player playerctld play-pause` | a [media key](#the-media-key): the source, the state, and the cover behind them |
| 6 Next | `playerctl --player playerctld next` | |
| 7 | | nothing |

| Dial | Turn | Press | Panel |
|---|---|---|---|
| 0 Mic | `deck-audio source up\|down 2` | `deck-audio source toggle` | level, with LIVE. It is the mic dial of the headset. |
| 1 Volume | `deck-audio sink up\|down 2` | `deck-audio sink toggle` | level |
| 2 Mix | left: `audio-mix voices 5`, right: `audio-mix music 5` | `audio-mix reset` | balance: Voices, Music. The ChatMix wheel of the headset sets it. |
| 3 Now playing | seek 5 s a tick: `playerctl --player playerctld position 5+\|5-` | play-pause | now playing, from the `media` source |

The key area of its deck is `{"inset": 4, "offset": {"x": -4, "y": -4}}`.

Two of its entries in full:

```json
{
  "id": "speakers",
  "icon": "speaker",
  "label": "Speakers",
  "press": ["/run/current-system/sw/bin/deck-setup-press", "Speakers"],
  "status": ["/run/current-system/sw/bin/deck-output-status"],
  "states": {
    "Speakers live": { "sub": "Active", "tone": "active" },
    "Speakers muted": { "sub": "Muted", "tone": "alert", "icon": "speaker-off", "blink": true },
    "default": { "sub": "Ready" }
  },
  "refresh": ["audio"]
}
```

The media key is the key in [The media key](#the-media-key), with the id `media`.

```json
{
  "id": "seek",
  "turn": ["playerctl", "--player", "playerctld", "position", "{step}{direction}"],
  "directions": { "left": "-", "right": "+" },
  "step": 5,
  "press": ["playerctl", "--player", "playerctld", "play-pause"],
  "status": { "source": "media" },
  "refresh": ["media", { "interval": 10 }],
  "panel": { "kind": "now-playing" }
}
```

The status commands of the desk print the state in the [one form](#states):

| Command | Output |
|---|---|
| `deck-audio source status` | `live` or `muted`, then `level=88` |
| `deck-audio sink status` | the same, for the output |
| `audio-mix status` | `position=0` |
| `deck-output-status` | `Speakers live`, `Arctis Nova 3X muted`, and the other setups |
| `studio video status` | `on` or `off` |

## Calibrate the key area

On some decks, the screen under the key caps is not in the centre. Then the faces are not in the centre of the caps. The key area moves the face and makes it smaller, so that it is in the middle of the cap.

- `inset`: the pixels to remove from each side of the key image. The face is 120 − 2 × `inset` pixels square. tally lays out the face at that size: the icon, the text and the corners are all made for it.
- `offset.x`, `offset.y`: the pixels to move the face. A negative `x` moves it to the left. A negative `y` moves it up. Each must be from −`inset` to `inset`, so the face stays in the key image.
- All other parts of the key image are black.

The default is `inset` 0 and offset 0: the face fills the key.

To find the values:

1. Stop the tally service: `systemctl --user stop tally`.
2. Run `tally calibrate --config ~/.config/tally/config.json`. Each key shows the test pattern: bands of 2 px from each edge (red, orange, yellow, green, blue, white), dark grey in the middle, and a white cross at the centre.
3. Look at the keys from your seat.
4. Turn the first dial (left) to move the pattern left or right.
5. Turn the second dial to move the pattern up or down.
6. Turn the third dial to change the inset. Increase it until the red band shows on all four sides.
7. Stop when the bands are the same on each side and the cross is in the centre of the cap.
8. Push Ctrl-C. tally prints the `keyArea` to use.
9. Put that `keyArea` in your config.
10. Start the service again.

You can also give the values: `tally calibrate --inset 3 --offset-x -3`. To write the pattern to `DIR/calibrate.png` and not use the deck, add `--out DIR`.

On dan-desktop, the screen is to the right and low. Its key area is `{"inset": 4, "offset": {"x": -4, "y": -4}}`: a face of 112 px at x 0 to 111 and y 0 to 111.

## The design

The tokens are in [`look/theme`](look/theme). `theme.Defaults()` gives the sizes, and the `theme` object of the config changes them (see [Theme](#theme)).

The approved mockup drew a key at 182 px. A real key is 120 px. `theme.Original()` gives the first sizes: the mockup scaled by 120/182, with a larger label and state word. The defaults are larger. They come from tests on the deck with the [configuration mode](#configuration-mode). Thus the text is easy to read on the 14 mm key and on the strip.

- Font: Barlow Condensed, 500, 600 and 700. Labels in capitals, letter spacing 0.04 em.
- Icons: 24-unit stroke icons, stroke 2, round caps and joins. The play, previous and next icons have a fill.
- The strip: background `#050506`, separators `#1E1F22`, text `#F4F4F5`, muted `#A5A8AE`, track `#26282C`.

tally draws each face as SVG. Its own rasterizer in pure Go makes the pixels ([`look/render/raster`](look/render/raster)). tally loads only the fonts in the binary, so a face looks the same on every machine.

## Development

The code of tally is in Go. The program for the Harmony remote is in Zig. [mise](https://mise.jdx.dev) pins both toolchains. [`./run`](run) holds every build command, so CI runs the same commands as you do.

```sh
mise install
./run check     # gofmt, go vet (also for Windows), a macOS build, the allowed modules, and the release.json test
./run test      # the tests, with -race
./run render    # draw examples/desk.json to dist/render
./run build     # one binary for this machine, in dist/tally
./run release   # the release binaries, the unit, the program for the Harmony remote and checksums, in dist/release
./run remote    # the program for the Harmony remote: its tests, its build and the simulated cases
./run harmony status  # the program on a real Harmony remote: install, status, rollback, uninstall, restart
```

The race detector needs a C compiler. On NixOS, `./run test` gets one with `nix shell nixpkgs#gcc`. The MPRIS and display tests start a private `dbus-daemon`. If there is no `dbus-daemon`, these tests skip.

To run from the source, use `go run . --config FILE`.

The tests compare the drawings with the files in [`testdata/golden`](testdata/golden). These files use the first sizes, so these tests draw with `theme.Original()`, not with the defaults. [`docs/architecture.md`](docs/architecture.md) gives the pixel rule.

[`testdata/render`](testdata/render) holds the files of `tally render --faces` on `examples/desk.json`, with the defaults. Go writes them. When you change a face, do these steps:

1. Run `mise exec -- go test ./internal/cli -run TestRenderParity -update`.
2. Look at the new PNG files.
3. Commit the PNG files.

[`docs/deck.png`](docs/deck.png) is the `deck.png` of `./run render`. When the design changes, run `./run render`. Then copy `dist/render/deck.png` to `docs/deck.png`.

### Releases

Every green push to trunk is a release. Its version is `MAJOR.COMMITS.RUN`: the major from [`MAJOR`](MAJOR), the commit count of trunk, and the CI run number. A local build has a timestamp in place of the run number.

The CI workflow does these steps:

1. It runs the tests.
2. It builds the binaries one time.
3. It checks the flake with these binaries.
4. It publishes the binaries.

The release tag is on a child commit of the trunk commit. That commit adds `nix/release.json`, with the version, and the URL and hash of each binary. The flake reads that file, so only a release tag has a package.

### Architecture

The binary is static (`CGO_ENABLED=0`). It reads the deck through hidraw. It speaks the PulseAudio protocol and D-Bus itself. The fonts are in the binary. The Nix package installs the release binary with no change, so Nix runs the binary that CI tested.

| Package | What it does |
|---|---|
| `main.go` | Calls `cli.Main` with the wiring of `internal/app`. |
| `internal/app` | The wiring of the `tally` binary: every standard module of a system, in order, with the drivers of that system. One file for each system. |
| `internal/cli` | The commands: the daemon, `check`, `render`, `calibrate` and `theme`. It reads and writes the saved values of the configuration mode. It takes the wiring (`cli.System`) and knows no module. |
| `internal/config` | Reads and checks the layout. |
| `internal/engine` | The loop of the daemon. One goroutine owns all the state of the keys and dials, of the configuration mode and of the sleep. Commands and timers send their results to it. |
| `internal/core`, `internal/module` | The contracts between the engine and the modules: sources, actions, topics, the composite actions and the lanes. |
| `internal/modules/command` | The command module: the `exec` action, a status from a command, and the `follow` trigger. |
| `internal/modules/audio` | The audio module: the `audio` trigger, the `audio.recording` and `audio.needs` sources, the mute of the input, and the `audio` section. |
| `internal/modules/media`, `internal/modules/display` | The media and display modules: their sources, triggers and actions. |
| `internal/modules/atem` | The ATEM module: the `atem` source and the `atem.fade` action, the fade state machine, and the lanes of the switchers. |
| `internal/modules/camera` | The camera module: the `camera` source, its actions and the overlay of the camera key. |
| `internal/modules/headset` | The headset module: the `headset` source and section, and its rules. The rules are the auto switch, the mute switch, the ChatMix wheel and the pause of the media. It also has the overlays and guards of the output and mic keys. |
| `internal/surface` | The deck adapter: finds the deck, draws the images and reads the keys, dials and strip. |
| `internal/art` | The cover cache. |
| `driver/streamdeck` | Public. The Stream Deck + protocol over hidraw. |
| `driver/...` | Public. The drivers of the modules: PulseAudio (`pulse`), and MPRIS and GNOME's Mutter on D-Bus. Also the ATEM protocol for fade to black (`atem`), and which program uses a camera (`camuse`, PipeWire and `/proc`). Also the Arctis Nova 3X dongle over hidraw (`arctis`). |
| `look/render` | Public. Makes the SVG of each face and panel. `look/render/textwidth` measures text, and `look/render/raster` makes the pixels. |
| `look/view`, `look/theme`, `look/fonts` | Public. The views that the engine sends, the design tokens, the icons and the fonts. |
| `look/jpeg444` | Public. The JPEG encoder for the deck. |
| `clock`, `retry`, `jsfmt` | Public. The clock and its fake for tests, the restart loop of the drivers, and the JavaScript number formats. |
| `desktopentry` | Public. The name of an app id from its desktop file, for the camera and mic names. |

The engine, the config and the look do not run commands. They use no D-Bus, HID or network. All packages build for Windows and macOS. `./run check` checks this. `TestModuleIndependence` checks the import rules of [`docs/architecture.md`](docs/architecture.md).

### Library level

The `tally` binary is the config level: one app with every standard module. The JSON config selects which modules mount. The library level is your own `main.go`. It gives your own list of modules to `cli.Main`.

[`examples/avdeck`](examples/avdeck) is a small example: the start of the AV deck on a Raspberry Pi. It has the command, Denon, CEC and IR modules. Run it as the `tally` binary:

```sh
go run ./examples/avdeck check --config examples/avdeck/layout.json
```

To remove a module, delete its package and its line in each wiring file.

The packages outside `internal/` are public: the drivers (`driver/...`), the look (`look/...`), `clock`, `retry`, `jsfmt` and `desktopentry`. You can import one of them alone. For example, import `github.com/danielbodart/tally/driver/streamdeck` to control a deck with your own code. The core, the modules and the app stay in `internal/` until their contracts are stable.

These Go modules outside the standard library link: `github.com/godbus/dbus/v5`, `github.com/jfreymuth/pulse`, and `github.com/flynn/noise` with `golang.org/x/crypto` and `golang.org/x/sys`. If another Go module links, `./run check` fails. The renderer uses only the standard library.

## Licence

MIT. The Barlow fonts in [`look/fonts/`](look/fonts/) are by The Barlow Project Authors, under the [SIL Open Font License 1.1](look/fonts/OFL.txt). Some icons in [`look/theme/icons/`](look/theme/icons/) come from other icon sets: see [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
