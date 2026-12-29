# tally

A daemon for the Elgato Stream Deck + on Linux. One JSON file sets what each key and dial does and shows. The keys and the LCD strip use one design: "Broadcast desk", like a vision mixer. Solid colours show the state from across the room.

![The deck as tally draws it](docs/deck.png)

> A *tally light* is the red lamp on a studio camera. It tells the room which camera is live.

- Keys run commands. A status command picks what the key shows.
- Dials run a command for each turn and for a press. Their LCD segment shows a level, a balance or what plays now.
- A key can fade a Blackmagic ATEM to black and show its state.
- A camera key turns a camera on and off, fades its ATEM to black, and shows which program uses the camera.
- A key can have a long press and a double tap.
- A built-in media key shows what the last active player plays, with its cover.
- The design is in the binary, with its fonts. There is nothing to install. The config can change the sizes and the font weights.

## How it works

- **Keys.** A key has a `press` command and a `status` command. The first line of the status output selects a state. Each state sets the icon, the label, the state word and the colour.
- **Refresh.** A key or dial runs its status again after its own commands, and on its triggers: a change in the sound server, a change of the media player, a fixed interval, or a line from any command you name.
- **Dials.** Turns are added up while a command runs. When it ends, one command gets the total. So a fast turn does not queue a hundred commands.
- **Panels.** A dial's command can print the new state. The panel then shows it at once. If the command prints nothing the panel can read, tally runs the status command.
- **Touch.** A tap on an LCD segment is a press of the dial below it.
- **Faults.** tally waits for the deck if it is not there, and opens it again after an unplug. A command that fails shows FAILED on its key for 1.5 s and goes to the journal. An ATEM that is not reachable shows OFFLINE, and tally connects again when it comes back.
- **Sleep.** The deck can turn off while a source has a state. On GNOME, it can turn off when the monitors go off. Any touch on the deck turns it on again and does nothing else. See [Sleep](#sleep).
- **Headset.** With a SteelSeries Arctis Nova 3X, a key shows the battery, the Bluetooth mode and when the headset is off. The mute switch on the headset controls the mic. See [Headset](#headset).
- **Stop.** On SIGTERM, tally clears the deck.

Only one program can use the deck. Stop StreamController or Bitfocus Companion before you start tally.

## Install

### With Nix and home-manager

Pin a [release](https://github.com/danielbodart/tally/releases) tag. The package is that release's binary, fetched by hash. Trunk has no package; only the tags have one.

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
| `enable` | `false` | Runs tally as a systemd user service with the graphical session. It restarts always. |
| `package` | the flake's package | The tally package to run. |
| `settings` | `{"version": 2}` | The layout. It becomes the JSON file that tally reads. It must have `version = 2`. |
| `checkConfig` | `true` | Runs `tally check` on the settings when you build the configuration. A bad layout fails the switch, not the service. |
| `path` | `[ pulseaudio playerctl systemd ]` | Packages put in front of the service's PATH, for the commands of your layout, for example `playerctl` and `pactl`. tally itself needs none of them. |
| `playerctld` | `true` | Turns on `services.playerctld`. Then `playerctl --player playerctld` controls the player that played last, as GNOME's media keys do. tally starts after it. A D-Bus file in your data directory makes a D-Bus call start the same systemd unit, so there is only one playerctld. |

The deck must be readable by your user. On NixOS, the `uaccess` udev tag does this for the user at the seat. Elgato's vendor ID is `0fd9`.

### Without Nix

Each green build of trunk is a [release](https://github.com/danielbodart/tally/releases/latest). It has a binary for x64 and arm64, and a systemd user unit. The binary is static: it needs no libraries.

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
tally check --config FILE                    # check the layout, and exit
tally render --config FILE --out DIR         # draw every face as PNG files
tally render --config FILE --out DIR --live  # also run each status once, and draw the deck as it is now
tally render --config FILE --out DIR --faces # also write each key face alone, without the key area's margin
tally render --config FILE --out DIR --config-mode
                                             # also draw the configuration mode, as config-mode-*.png
tally calibrate [--config FILE] [--inset N] [--offset-x N] [--offset-y N]
                                             # show the test pattern on every key
tally theme [--config FILE]                  # print the values that the configuration mode saved
tally theme --reset                          # remove the values that the configuration mode saved
tally --version
```

Use `render` to see a layout without the deck. It writes each state of each key and panel, and `deck.png`, the whole deck. Each `key-*.png` is the 120 × 120 image that the deck gets, with the key area applied. With `--faces`, each `face-*.png` is the face alone. The output key and the mic key of the [`headset` section](#headset) also get their headset faces, as `key-<n>-headset-*.png`. A key in the `recording` list of the [`audio` section](#the-audio-section) also gets `key-<n>-recording-*.png`. A key in its `needs` also gets `key-<n>-needs-missing.png`. A key with `longPress` also gets the ring of a hold, as `key-<n>-hold-30.png`, `-70` and `-100`. A camera key gets each state, `live-app`, the hold on READY and FTB, as `key-<n>-ready-hold-30.png` and so on, and the fade to each target at 0, 30, 70 and 100 %, as `key-<n>-fading-ftb-30.png` and so on.

## The layout

The file has a version and eight optional fields.

```json
{
  "version": 2,
  "brightness": 70,
  "keyArea": { "inset": 3, "offset": { "x": -3, "y": 0 } },
  "keys": [ ... ],
  "dials": [ ... ],
  "theme": { ... },
  "sleep": { ... },
  "audio": { ... },
  "media": { ... }
}
```

- `version`: the schema of the file. It must be `2`. A file without it fails `tally check`. To move a version 1 file, see [Moved in version 2](#moved-in-version-2).
- `brightness`: 0 to 100.
- `keyArea`: the part of each key's screen that shows under the key cap. See [Calibrate the key area](#calibrate-the-key-area).
- `keys`: up to 8. Keys 0 to 3 are the top row, left to right. Keys 4 to 7 are the bottom row. Use `null` for a blank key.
- `dials`: up to 4, left to right. Use `null` for a dial that does nothing and a blank panel.
- `theme`: the sizes, spaces and font weights of all keys and panels. See [Theme](#theme).
- `sleep`: the deck turns off while a source has a state, for example while the monitors are off. See [Sleep](#sleep).
- `audio`: the keys that show the programs that record, and the inputs that they need. See [The `audio` section](#the-audio-section).
- `media`: the settings of the media source. See [The `media` source](#the-media-source).

A command is always a list of strings, for example `["playerctl", "next"]`. tally does not use a shell. To use one, write `["sh", "-c", "..."]`.

### States

A key or a dial shows a state. A state has a name and fields. A status gives the state. A status is a command, or a source of tally:

| Status | What it is |
|---|---|
| `["cmd", "arg"]` | A command. Its output gives the state. |
| `{"cmd": ["cmd", "arg"]}` | The same command, in the long form. |
| `{"source": "media"}` | A source of tally. Add `"args": [...]` if the source takes arguments. |

The output of a status command gives the state by one rule:

1. Line 1, trimmed, is the name of the state.
2. Each later line of the form `key=value` is a field. tally trims the key and the value. It ignores the other lines.
3. If line 1 has a `=`, it is a field, and there is no name line. Then the field `state` gives the name.
4. Empty output, or a command that fails, gives the default state: no name and no fields.

For example, `deck-audio source status` prints:

```
live
level=88
```

The state is `live`, with the field `level` = `88`. A balance dial's status can print only `position=-20`.

A key selects its face by the name. If no state of the key has the name, it uses the state `default`, if there is one. `{field}` in a `label`, a `sub` or an `image` becomes the value of that field. A field that the state does not have becomes empty, and then the key's own field shows.

A failed status shows the default state, and tally writes the failure to the journal. A status that more keys or dials share runs one time, and writes one line, with no key name: `status: deck-output-status exited 1: ...`.

### Actions

`press`, `longPress`, `doubleTap` and a dial's `turn` and `press` are actions. An action is one of:

| Action | What it does |
|---|---|
| `["cmd", "arg"]` | Runs the command. |
| `{"action": "media.pause-playing", "args": [...]}` | Runs an action of tally by its name. `args` is optional. |
| `{"all": [action, ...]}` | Runs the actions at the same time, and waits for all of them. |
| `{"then": [action, ...]}` | Runs the actions one after the other. It stops at the first that fails. |
| `{"wait": {"delay": "300ms"}}` | Waits for a time. |
| `{"wait": {"source": "media", "state": "paused", "timeout": "2s"}}` | Waits until the source shows the state. At the timeout, the wait fails. |
| `{"wait": {"source": {"cmd": ["studio", "video", "status"]}, "state": "on", "every": "2s"}}` | The same, and runs the status again every 2 s while it waits. |

The actions of tally:

| Action | What it does |
|---|---|
| `media.pause-playing` | Pauses the active player, if it plays. tally holds the pause. |
| `media.resume` | Plays the player again that `media.pause-playing` paused, if the pause still holds: the same player is the active one, and it stayed paused. Then tally drops the pause. |
| `media.forget-pause` | Drops the pause, so `media.resume` does nothing. |

tally also drops the pause when another player becomes the active one, or when you play the player after tally saw it paused. It writes one line to the journal then.
| `audio.mute-input` | Mutes the default input of the sound server. |
| `audio.unmute-input` | Unmutes the default input of the sound server. |

A wait runs its source again when it starts, so it sees what the steps before it did. While it waits, it also runs the source again on the source's own trigger: the media source on `media`. A status command has no trigger of its own: give it `every`. A wait has no timeout unless you give one.

A time is a number with a unit, such as `300ms`, `2s` or `1m`. `tally check` checks each name and each time.

When a step of `all` or `then` fails, tally writes one line for each step that failed, with its place in the action: `scene press all[1]: bad exited 1: ...`.

### Keys

| Field | What it does |
|---|---|
| `id` | The name of the key in the journal, such as `mic`. Letters, digits, `_`, `.` and `-`. Each id must be unique among the keys and the dials. Without an id, the journal says `key 0`. |
| `press` | The [action](#actions) to run on a press. |
| `longPress` | The action to run when you hold the key. See [Gestures](#gestures). |
| `doubleTap` | The action to run when you tap the key two times. See [Gestures](#gestures). |
| `status` | The [status](#states) that gives the state. |
| `icon`, `label`, `sub`, `tone`, `accent` | The key's own face. A state replaces these field by field. |
| `image` | An image behind the face: a URL, usually `"{art}"`. See [The media key](#the-media-key). |
| `imageOverlay` | The opacity of the black over the image, from 0 to 1. The default is `0.55`. |
| `states` | A map from a state name to a face. See below. |
| `refresh` | The triggers that run `status` again. See below. |

The [`audio` section](#the-audio-section) names a key by its `id`: to show the program that records, and NO MIC.

The name of the state selects the face, and its fields fill `{field}`. See [States](#states).

The fields of a face:

- `icon`: a built-in icon, or your own path: `{"d": "M4 4h16v16H4z", "filled": false}` on a 24-unit grid. The built-in icons are `speaker`, `speaker-off`, `headset`, `headset-off`, `camera`, `camera-off`, `play`, `pause`, `previous`, `next`, `fade-to-black`, `mic` and `mic-off`. The `-off` icons have a diagonal strike, for a muted or off state.
- `label`: the name, in capitals. A long label goes on two lines, and gets smaller if it must.
- `sub`: the state word below the label.
- `tone`: the colours.
- `accent`: the key's own colour, as `#RRGGBB`. Only the `colours` [preset](#presets) uses it. The other presets ignore it.
- `blink`: only in a state. `true` makes the key blink while it is in the state. `false` stops the blink of a built-in state, such as FTB of the camera key. The key swaps between the state's tone and the `idle` tone. The icon and the words stay. All blinking keys blink together, at the rate of `theme.blink`. The failure face does not blink. A face that tally sets in place of the state, such as OFF and BLUETOOTH of the headset or NO MIC, does not blink. While the deck sleeps, no key blinks.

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
| `pending` | dark grey, red state word | a change in progress |

The table gives the colours of the `native` preset. The other [presets](#presets) give other colours to the same tones.

### Gestures

A key can have a long press and a double tap. Each is an [action](#actions), as `press` is. Both are optional.

```json
{ "label": "Speakers", "press": ["audio-switch", "Speakers"], "longPress": ["deck-audio", "sink", "toggle"] }
```

- A key with no `longPress` and no `doubleTap` acts at once, on key down.
- A key with `longPress` acts its `press` when you release it, if you release it in less than 500 ms. At 500 ms, `longPress` runs while the key is still down. The release then does nothing.
- While you hold the key, a ring traces its edge clockwise from the top. The ring starts at 200 ms, so a tap shows nothing. It is full at 500 ms. The ring is amber on a dark face. On a face where amber does not show, the ring has the colour of the label, for example white on red.
- A key with `doubleTap` waits 250 ms after you release a tap. If you push it again in that time, `doubleTap` runs at once, and the release does nothing. Else `press` runs when the time ends.
- A key with both: a hold is the long press, and two taps are the double tap.
- Set the times in [`theme.gestures`](#theme).
- A push that wakes the deck does not start a hold. When the deck goes to sleep, or the configuration mode starts, a hold ends and does nothing. Its release does nothing either, and does not wake the deck.

The taps on the deck of dan-desktop take 70 to 120 ms, and the gap of a double tap is 79 to 150 ms. A deliberate hold takes 729 to 1020 ms. The defaults leave a margin on each side.

### The rings

The ring on the edge of a key has three meanings:

| Ring | Meaning |
|---|---|
| It fills while you hold the key. | Keep holding. See [Gestures](#gestures). |
| It fills after you release the key. | The fade runs. See [the camera key](#the-camera-key). |
| It laps: it goes round once a second, then starts again at the top. | tally waits. |

The rule for a transition: the key shows the dark `idle` face, with a ring in the colour of the state it goes to. The fade to black has a red ring. STARTING has the amber ring of READY.

The FAILED border has the width of the ring. Set the width with `theme.key.borderWidth`.

tally waits in these cases:

- A command of a key (`press`, `longPress` or `doubleTap`) still runs 200 ms after it started. The ring laps until the command ends. A command that ends in less than 200 ms shows no ring, so a fast command does not flicker. A command that fails shows FAILED, as before.
- The `atem.fade` action of a key waits for the ATEM for more than 200 ms.
- The camera key is STARTING: the power is on, and the ATEM is not connected yet. The ring has the colour of READY.

A command does not tell the state it goes to. So its waiting ring shows on the key's own face, in the colour of a hold: amber on a dark face, else the colour of the label. It has no power mark and no words. A hold or a fade wins over it. The key draws it at most once in 40 ms. The press of a setup key, such as `audio-switch`, follows the same rule, but it is near instant, so it shows no ring. The switch that the headset power starts (`autoSwitch`) has no key, so it shows no ring.

### The camera key

The camera key is a camera behind a smart plug and the fade to black of its ATEM, on one key. It is a plain key on the `camera` source and actions. The `camera` object at the top of the file gives the camera of each key, by the key's `id`. The `atem` object gives the switchers. See [The ATEM](#the-atem).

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
        "starting": { "sub": "Starting", "tone": "idle" },
        "ready": { "sub": "Ready", "tone": "on" },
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

Each name in the `camera` object is the `id` of a key. That key must have `"status": {"source": "camera", "args": [<id>]}`. `tally check` fails when it does not.

The fields of a camera in the `camera` object:

| Field | Default | What it does |
|---|---|---|
| `atem` | | The name of the switcher in the `atem` object. Needed. `tally check` fails when the `atem` object does not have it. |
| `power.on`, `power.off` | | The commands that turn the power on and off. Needed. They run with the `exec` action. |
| `power.status` | | The command that tells the power. It prints `on` or `off` on its first line. Other output, or a failure, means not known. Needed. |
| `power.every` | `"30s"` | The time between two runs of `power.status`. |
| `device` | none | A part of the camera's V4L2 name, in any case, as `/sys/class/video4linux/*/name` gives it. With it, the key shows which program uses the camera. |

The key's `states` give the faces. A state that the key does not name has the key's own face. The states of the `camera` source:

| State | When | Face on Dan's desk |
|---|---|---|
| `off` | The power status says off. | dim, OFF |
| `unknown` | The power is not known, and the ATEM is not connected. | dim, UNKNOWN |
| `starting` | The power is on, and the ATEM is not connected yet. | dark (`idle`), STARTING, a [waiting ring](#the-rings) in the colour of READY |
| `ready` | The ATEM is connected, and no program uses the camera. | amber (`on`), READY |
| `live` | A program uses the camera. | green (`active`), the name of the program |
| `ftb` | The ATEM's output is black. | red (`alert`), crossed-out camera, FTB, blinks |
| `fading` | A fade runs, or tally waits for it after a tap. | dark (`idle`), FADING, the icon of the target state, a ring in the colour of the target state |

The fields of the state:

| Field | What it is |
|---|---|
| `base` | The state without the fade: `off`, `unknown`, `starting`, `ready`, `live` or `ftb`. |
| `power` | `on`, `off` or `unknown`. |
| `atem` | The state of the switcher: see [The ATEM](#the-atem). |
| `use`, `app` | `use` is `on` while a program uses the camera. `app` is the name of the program. |
| `target`, `progress` | While `fading`: the state at the end of the fade, and the part of the fade that ran, 0 to 1. |
| `failed` | `true` while the key shows FAILED after a fade. |

In the state `live`, the state word is the name of the program, for example ZOOM. When the name is too wide or not known, the word is the state's `sub`. This is the rule of the mic key with `recording`.

The actions:

| Action | What it does |
|---|---|
| `camera.toggle` | The tap. Its argument is the key's `id`. |
| `camera.power` | Turns the power on or off. Its arguments are the key's `id`, then `on` or `off`. |

What a press does:

- Power off, or not known: a tap turns the power on, at once on key down. The key has no long press and no double tap in these states.
- Starting: a tap does nothing. A long press turns the power off.
- Ready, live or FTB: a tap toggles fade to black with `atem.fade`, when you release the key. A long press turns the power off.
- While you hold the key, the ring shows (see [Gestures](#gestures)), with a power mark in the top-right corner. The face is the face of the state without the fade. The word goes HOLD, then OFF? at half the ring, then OFF with the crossed-out camera when the power goes off.
- While a fade runs, a tap does nothing.

How the key shows a fade:

- On the release of the tap, the key shows `fading` at once. It does not wait for the ATEM.
- The target state is `ftb` on the way to black. On the way back it is `live` when a program uses the camera, else `ready`.
- The ring has the colour of the target state's tone: red to black, amber to READY, green to LIVE. It has no power mark and no HOLD or OFF? words.
- The ring follows the `progress` of the [`atem` source](#the-atem).
- When no fade starts within 1 s of the tap, the key shows FAILED for 1.5 s. Then it shows the real state.
- After the fade, the key shows FTB, READY or LIVE.
- The `fading` state sets the face. Without an `icon` of its own, the face has the icon of the target state. The ring colour always comes from the target state's `tone`.

How tally follows the power:

- tally runs `power.status` when the key starts, and then every `power.every`.
- After a power command, the key shows the new power at once. tally runs `power.status` at once, and again after 3 s and 10 s.
- When the ATEM connects, the power is on. When the ATEM goes offline, tally runs `power.status` again.
- The power status wins over the ATEM: after a power off, the ATEM tells that it is gone only some seconds later.
- A power command that fails shows FAILED on the key for 1.5 s.

How tally sees that a program uses the camera:

- Over PipeWire: a program links to the camera's `Video/Source` node. tally follows the PipeWire graph with `pw-dump --monitor`, so it gets an event at each change. The name is the `application.name` of the program's node or client. `pw-dump` must be on the PATH. Without it, tally writes one line to the journal and uses only the next way.
- Over V4L2: a program opens `/dev/videoN` itself, as Chrome and Zoom do. tally looks in `/proc/*/fd` of the user's own processes every 2 s. The name is the program's `comm`, for example `zoom` or `chrome`. PipeWire and WirePlumber open the device for their node, so they do not count.
- tally looks in `/proc` only while the camera is there. A camera that is off has no `/dev/videoN`.

### The ATEM

The `atem` object at the top of the file names the Blackmagic ATEM switchers:

```json
"atem": { "switchers": { "studio": { "host": "10.0.0.227" } } }
```

- A name has letters, digits, `_`, `.` or `-`. It names the switcher in the source and the action.
- tally connects to each switcher over UDP. A switcher that is not there is `offline`. tally connects again when it comes back.
- Two commands to one switcher never overlap. Two switchers do not wait for each other.

The `atem` source has the name of a switcher as its argument. Leave the argument out when there is one switcher. The name of the state is `offline`, `live`, `black` or `fading`. The fields:

| Field | What it is |
|---|---|
| `host` | The address of the switcher. |
| `switcher` | What the switcher tells: `offline`, `live`, `black` or `transition`. |
| `to` | While `fading`: `black` or `live`. |
| `progress` | While `fading`: the part of the fade that ran, 0 to 1. Until the switcher tells that the fade runs, it laps once a second. Then it follows the frames of the fade. When the switcher does not tell the length of the fade, it laps. |

- A fade from the ATEM's own FTB button is `fading` too. The direction comes from the state before the fade.
- While `fading`, the state changes at most once in 40 ms.

The action `atem.fade` toggles fade to black on mix effect 1. Its argument is the name of the switcher, as for the source. It ends when the fade starts. When the switcher is offline, it fails at once and shows no fade. It also fails when no fade starts within 1 s. The 1 s starts when no other command to the switcher runs. While a fade runs, it does nothing.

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
    "fading": { "sub": "Fading", "tone": "pending" }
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

- The label is the source: the site of the track's URL, for example SPOTIFY or YOUTUBE, or else the player's name. The now-playing panel shows the same source.
- The icon is pause while it plays, and play while it is paused or stopped.
- With no player, the key shows MEDIA and NO PLAYER, dim.
- The cover fills the face, under a black overlay, and the words are light on it. Until the cover is there, or if there is none, the key shows the plain face. Leave out `image` for no cover.

tally gets each image in the background, with a timeout of 10 s. It keeps 16 images in memory and 200 in `$XDG_CACHE_HOME/tally/art`. It takes only `https://` and `file://` URLs, and only a JPEG or a PNG of at most 2 MB, by the file's first bytes.

### The `media` source

`{"source": "media"}` reads the player over MPRIS on the session bus. It runs no command. playerctld follows the player that was active last, and tally reads it. "playerctld" never shows as a player.

The name of the state is `playing`, `paused`, `stopped` or `none`. `none` means no player. The fields:

| Field | What it is |
|---|---|
| `player` | The name of the player, for example `spotify`. |
| `url` | The URL of the track. |
| `source` | The site of the URL, by `hosts`, else the player, else `Media`. |
| `title`, `artist`, `album` | The track. |
| `art` | The URL of the cover. |
| `position` | The position in seconds. |
| `length` | The length in seconds, if it is known. |

A field that the player does not give is not there.

The `media` object at the top of the file names more sites, by host:

```json
"media": { "hosts": { "example.org": "Example" } }
```

The default hosts give names to YouTube, YouTube Music, Spotify, SoundCloud, Twitch, Vimeo, Netflix and the BBC. A host of your own replaces a default host with the same name.

A command of your own can give the same state: it prints `playing`, then `title=...`, `artist=...`, `position=...`, `length=...` and so on.

### The `display` source

`{"source": "display"}` tells the power of the monitors. It runs no command. The name of the state is one of these:

- `on`: the monitors are on.
- `off`: the monitors are off.
- `none`: tally cannot know. There is no session bus, or the desktop is not GNOME.

The state has no fields. `none` is not a failure: tally writes one line to the journal and tries again quietly. The `display` trigger fires at each change.

tally reads the `PowerSaveMode` of `org.gnome.Mutter.DisplayConfig` on the session bus. It does not poll. tally connects to the bus only if the config uses the source or the trigger.

### The `audio` section

The audio part of tally speaks to the sound server over the PulseAudio protocol (PipeWire's pulse server too). It keeps one connection for each thing that it follows. It gets an event at each change, and does not poll. It gives:

| Name | What it is |
|---|---|
| the trigger `"audio"` | A sink, source, card or default changes. See [Triggers](#triggers). |
| `{"source": "audio.recording"}` | The state `on` while a program records, else `off`. The field `app` is the name of the program, if it has one. |
| `{"source": "audio.needs", "args": ["vocaster_hostmic", "alsa_input..."]}` | The args are pairs: a default input, and the input that must be there while it is the default. The state is `missing`, with the field `input`, while that input is not there. Else it is `ok`. Without a connection to the sound server, it is the default state. |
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

`tally check` fails when an id is not the id of a key with a `status`. A dial, or a key with a `kind`, cannot be in the section.

### The programs that record

Put the id of the mic key in `recording`. The status of the key still gives the state `live` or `muted`. While the key shows its `live` state, tally adds what records:

- A program records: green (tone `active`), with the name of the program as the state word, for example FIREFOX or SLACK. The name is the `application.name` of the recording stream, as the sound server gives it. When the stream has no name, or the name is too wide for the key, the word is LIVE.
- Nothing records: grey (tone `idle`), with the word READY.

The other states, such as `muted`, show as the config gives them. A key that is not in the list works as before.

tally uses the rule of the mic indicator of GNOME Shell, so the deck and the top bar agree. A program records when a source that is not a monitor runs, and a recording stream is there that is not `org.gnome.VolumeControl` or `org.PulseAudio.pavucontrol`. The name comes from a stream of the default source, if there is one, and from an uncorked stream before a corked one.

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

The names are the node names, as `pactl list short sources` prints them. While the default input is `vocaster_hostmic` and the other input is not there, the key is dim with the crossed-out mic and the words NO MIC. A program that records from the virtual input does not make it green. When the device comes back, the key shows its status again.

- An entry applies only while its input is the default. With another default input, the key works as usual.
- The headset faces of the mic key come first. See [Headset](#headset).
- tally gets an event when an input comes or goes, or when the default changes. Without a connection to the sound server, the key shows its status.
- tally writes one line to the journal when the input goes, and one when it comes back.

### Triggers

| Trigger | When it fires |
|---|---|
| `"audio"` | A sink, source, card or default changes in PulseAudio or PipeWire. tally keeps one connection to the sound server for all keys, over the PulseAudio protocol. Bursts count as one event, 50 ms after the last. |
| `"media"` | The last active media player starts, pauses, stops or changes track. tally gets the MPRIS signals of playerctld on the session bus. |
| `"display"` | The monitors go on or off. See [The `display` source](#the-display-source). |
| `{"interval": 30}` | Every 30 seconds. |
| `{"follow": ["cmd", "arg"]}` | Each line the command prints. tally starts it again if it ends. |

### Dials

| Field | What it does |
|---|---|
| `id` | The name of the dial in the journal, as for keys. |
| `turn` | The [action](#actions) for a turn. `{direction}` becomes a word from `directions`. `{step}` becomes `step` × the number of ticks. Its output is the new state of the dial. |
| `directions` | The words for `{direction}`. The default is `{"left": "down", "right": "up"}`. |
| `step` | The amount for one tick. The default is 1. |
| `press` | The action for a press of the dial, or a tap on its panel. Dial 1 and dial 4 run it when you release the dial, so that their [chord](#configuration-mode) runs no command. The other dials run it when you push. A tap runs it at once. |
| `status` | The [status](#states) that gives the state. Its fields feed the panel. |
| `refresh` | Triggers, as for keys. |
| `panel` | What the LCD segment shows. |

The panels:

- `{"kind": "level", "label": "Volume"}`: a label, a big percentage and a bar. Add `"badge": true` to show LIVE next to the bar. It reads the field `level`, from 0 to 100. The name `muted`, or a field `muted=true`, makes the bar red and shows MUTED. `color` changes the bar's colour.
- `{"kind": "balance", "left": "Music", "right": "Voices"}`: two sides on one track. It reads the field `position`, from -100 to 100. Above 0 lowers the right side to 100 − position %. Below 0 lowers the left side to 100 + position %. The marker moves toward the louder side, and the fill runs from the centre to it, in that side's colour. `leftColor` and `rightColor` change the colours.
- `{"kind": "now-playing"}`: the source, the title, the artist and a progress bar. The bar moves once a second while it plays. Paused shows a PAUSED tag. Use `"status": {"source": "media"}`. It reads the state of [the `media` source](#the-media-source): the name, and the fields `source`, `title`, `artist`, `position` and `length`.
- `{"kind": "blank"}`, or no panel: nothing.

### Theme

The `theme` object selects a preset, and changes the sizes, the spaces and the font weights of the keys and the panels, the blink rate, the times of the gestures and the colours. It applies to all keys and all panels. A key or a panel cannot have its own theme. All fields are optional. A field that is not there keeps its default, so a config with no `theme` draws the design as it is.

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
| `night` | Night ink, for a dark room. The keys are near-black, with no fills. A lit key has an amber outline and amber words. The strip is amber on black. All colours are warm. |
| `colours` | Source colours. The design, and each key can have its own `accent`. A lit key (`active`) fills with its accent. A key that is on (`on`, `live`) shows a bar of its accent along its top edge, and its icon and its state word in the accent. An idle key (`idle`, `pending`) shows its icon in its accent. A faded key (`dim`) shows a hint of its accent in its icon. A key with no accent keeps the colours of its tone. |

The other fields of `theme` apply on top of the preset. A colour in `theme.colors` replaces the colour of the preset. A colour that is the same as the preset's colour follows the preset when the preset changes. The `color`, `leftColor` and `rightColor` of a dial panel have priority over the preset.

The lit tones are `active`, `on`, `alert` and the headset's Bluetooth tone. `theme.key.liveStyle` sets how they show:

- `fill`: the colour of the tone fills the key. This is the style of `native` and `colours`.
- `outline`: the key is dark. A line of `borderWidth` along its edge and its words have the colour of the tone. This is the style of `night`.

Without `liveStyle`, the key uses the style of the preset.

##### The on style (experimental)

In the outline style, a key in the `on` tone has a line in the `on` colour. In `night`, this colour is a weaker, greyer amber. `theme.key.onStyle` is an experiment that replaces it with a pattern in the full `active` colour, on the idle background. The pattern makes `on` different from a lit key, without a different colour. The fill style ignores `onStyle`.

- `tone`: the line in the `on` colour. This is the default.
- `dashed`: dashes along the edge, 3 border widths long.
- `dotted`: dots along the edge, 1 border width wide.
- `corners`: an L-shaped bracket at each corner.
- `hatch`: a band of diagonal stripes along the top edge.

`theme.key.onInk` sets the colour of the icon and the words of a pattern key:

- `lit`: the colour of the pattern. This is the default.
- `idle`: the colours of the idle key. Only the pattern has the colour.

`testdata/render-presets/night-on.png` shows each style with `night`, and `night-on@2x.png` shows it at 2x. These fields can change or go away when one style becomes part of a preset.

`testdata/render-presets/sheet.png` shows Dan's desk with each preset, from left to right: `native`, `night`, `colours`.

#### The other fields

This theme gives the sizes of the first design (`theme.Original()`). These sizes were the defaults before the defaults were tuned on the deck. Add it to a config and run `tally render` to see the result.

```json
"theme": {
  "key": { "iconSize": 40, "labelSize": 17, "subSize": 13, "strokeWidth": 2.25, "iconToLabel": 11, "cornerRadius": 7, "borderWidth": 3 },
  "panel": {
    "padTop": 18, "padX": 18, "padBottom": 14, "captionSize": 13, "barHeight": 6,
    "nowPlaying": { "padTop": 16, "padX": 16, "padBottom": 14, "artistSize": 15, "barHeight": 3 }
  }
}
```

The sizes are in pixels of the design. A key is 120 px, also when the key area makes the face smaller: the face is then scaled as one. A panel is 200 × 100 px.

`theme.key`:

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `iconSize` | 54 | 8 to 100 | The size of the icon. A label on two lines makes it smaller, to `minIconSize` at the least. |
| `minIconSize` | 24 | 8 to 100 | The smallest size that a label on two lines leaves for the icon. When `iconSize` is smaller, the icon stays at `iconSize`. |
| `labelSize` | 26 | 8 to 40 | The largest size of the label. |
| `minLabelSize` | 12 | 6 to 40 | The smallest size that tally tries for a long label, in steps of 0.5. It must not be more than `labelSize`. A word that is too wide still gets smaller. |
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
| `borderWidth` | 5 | 1 to 10 | The width of the ring, of the FAILED border, of an outline and of the accent bar. The theme of the first design sets 3, the width of the TypeScript tally. |
| `liveStyle` | the preset's | `"fill"` or `"outline"` | How the lit tones show. See [Presets](#presets). |
| `onStyle` | `"tone"` | `"tone"`, `"dashed"`, `"dotted"`, `"corners"` or `"hatch"` | Experimental. How the `on` tone shows in the outline style. See [The on style](#the-on-style-experimental). |
| `onInk` | `"lit"` | `"lit"` or `"idle"` | Experimental. The colour of the icon and the words of an `on` key with a pattern. |
| `labelWeight` | 600 | 500, 600 or 700 | The font weight of the label. |
| `subWeight` | 500 | 500, 600 or 700 | The font weight of the state word. |

The icon, the label and the state word are one stack. tally centres the stack in the face, so the key has no separate top and bottom padding. To move the face, use the [key area](#calibrate-the-key-area).

The fonts in the binary are Barlow Condensed 500, 600 and 700, so these are the only weights. On a cover, the media key uses the next weight up, to 700 at the most.

`theme.panel`:

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `padTop` | 14 | 0 to 40 | The space from the top edge to the cap top of the first line of text, on the level and balance panels and the panels of `tally calibrate`. |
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
| `tickOverhang` | 4 | 0 to 20 | How far the centre line goes above and below the balance bar. |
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
| `tagPadX` | 5 | 0 to 20 | The space inside the tag, left and right of the word. |
| `tagPadY` | 4 | 0 to 20 | The space inside the tag, above and below the word. |
| `tagRadius` | 3 | 0 to 20 | The radius of the corners of the tag. |
| `tagGap` | 8 | 0 to 40 | The least space from the source to the tag. A longer source is cut with "…". |
| `barHeight` | 8 | 1 to 20 | The height of the progress bar. |

`theme.blink`: the rate of the states with `blink`, in milliseconds.

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `on` | 500 | 100 to 2000 | How long a blinking key shows the tone of its state. |
| `off` | 500 | 100 to 2000 | How long a blinking key shows the `idle` tone. |

`theme.gestures`: the times of the [gestures](#gestures), in milliseconds.

```json
"theme": { "gestures": { "longPress": 500, "doubleTap": 250, "holdFrom": 200 } }
```

With Nix: `theme.gestures.longPress = 600;` in `services.tally.settings`.

| Field | Default | Bounds | What it does |
|---|---|---|---|
| `longPress` | 500 | 200 to 2000 | How long you hold a key before its long press runs. |
| `doubleTap` | 250 | 100 to 1000 | How long a key waits after a tap for a second tap. |
| `holdFrom` | 200 | 0 to 1950 | When the ring of a hold starts. It must be less than `longPress`. |

`theme.colors`: the main colours, as `#RRGGBB`. Each key tone has one main colour. tally sets the other colours of the tone. The defaults in the table are those of `native`. A preset can have other defaults.

```json
"theme": {
  "colors": { "active": "#14C8B4", "level": "#22B8E6" }
}
```

With Nix: `theme.colors.active = "#14C8B4";` in `services.tally.settings`.

| Field | Default | What it is |
|---|---|---|
| `idle` | #26282C | The background of the `idle` tone. `live` and `pending` use it too. |
| `active` | #2BD46A | The background of the `active` tone. |
| `on` | #FFB000 | The background of the `on` tone. |
| `live` | #4BE08A | The state word of the `live` tone. |
| `alert` | #D61F26 | The background of the `alert` tone. |
| `dim` | #1B1C1F | The background of the `dim` tone. |
| `pending` | #FF5A5F | The state word of the `pending` tone. |
| `bluetooth` | #4DA3FF | The background of the headset key on its Bluetooth link, when its setup is active. |
| `bluetoothIdle` | #183A63 | The background of the headset key on its Bluetooth link, when another setup is active. |
| `level` | #2BD46A | The level bar and the LIVE badge. |
| `muted` | #D61F26 | The level bar and the MUTED badge of a muted level. |
| `left` | #4DA3FF | The left side of the balance (Mix) panel. |
| `right` | #FFB000 | The right side of the balance (Mix) panel. |
| `progress` | #4DA3FF | The progress bar of the now-playing panel while it plays. |
| `track` | #26282C | The empty part of the bars. |
| `warn` | #FFB000 | The border and the FAILED word of a failed command. |
| `batteryLow` | #FFB000 | A low battery. |
| `batteryCritical` | #FF5A5F | A very low battery. |

tally sets the ink of a background: the icon, the label and the state word. It uses a dark ink (a very dark colour of the same hue) or white, whichever gives the higher contrast (WCAG 2). The `idle` and `bluetoothIdle` keys keep a softer state word, and the `dim` keys keep a faint ink. A colour that is the preset's colour keeps the inks of the preset exactly. A `color` of a dial panel (`color`, `leftColor`, `rightColor`) has priority over `level`, `left` and `right`.

A short form and one of its long forms cannot be in the same object. For example, `padX` with `padLeft` is an error. `padX` with `padTop` is correct.

All spaces between text are from a baseline to the cap top of the next line. The level caption is on the same baseline as the level figure.

The blank panel has no sizes. The key image (120 px) and the strip (800 × 100 px, 200 px for each panel) do not change: the hardware sets them. The panels of the configuration mode keep their colours, so they stay easy to read.

`tally check` also checks that the parts fit:

- On a key, the icon must fit inside `padX` and `padY`. An icon of `minIconSize` (or `iconSize`, if smaller), two lines of label at `labelSize` and a state word must fit in 120 − 2 × `padY` px.
- On each panel (level, balance, now playing, and the panels of `tally calibrate`), the text must end 2 px or more above the bar or the bottom caption. No part can go out of the panel.

The panels do not measure your text: a long level caption can still touch the figure. Look at the result with `tally render`.

### Sleep

The deck sleeps while a source has a state. Its brightness is then 0, so it is dark. When the source leaves the state, the deck comes on with its brightness. With no `sleep` object, the deck never sleeps.

On GNOME, this makes the deck sleep while the monitors are off:

```json
"sleep": { "source": "display", "state": "off" }
```

Any source can be the sleep's source, for example a command that tells the power of a projector. tally does not know the display: the `display` source gives the state. See [The `display` source](#the-display-source).

Any touch on a sleeping deck wakes it and does nothing else: a key, a dial push or turn, or a touch of the strip. On GNOME, a press on the deck also wakes the monitors.

After a wake by the deck, a short quiet time follows. In the quiet time, input does nothing. So the release of the waking key, or the rest of a dial nudge, does not act. The quiet time lasts `quietMs` from the waking touch. While a dial turns, it lasts until `quietGapMs` after the last step, but not more than `quietMaxMs` from the wake. A push in the quiet time also makes its release do nothing, when it comes. A wake by the source (the mouse or the keyboard wakes the monitors) has no quiet time.

If the configuration mode is on when the deck sleeps, it saves and ends.

```json
"sleep": { "source": "display", "state": "off", "quietMs": 250, "quietGapMs": 100, "quietMaxMs": 1000 }
```

| Field | Default | What it does |
|---|---|---|
| `source` | | The source to follow: a source name, such as `"display"`, or any form of a status. Necessary. |
| `state` | | The name of the state in which the deck sleeps, such as `"off"`. In any other state, the deck is awake. Necessary. |
| `quietMs` | `250` | The quiet time after a wake by the deck, in milliseconds: 0 to 5000. |
| `quietGapMs` | `100` | While a dial turns, the quiet time lasts this long after the last step: 0 to 1000. |
| `quietMaxMs` | `1000` | The longest quiet time, from the wake: `quietMs` to 10000. |

### Headset

tally reads a SteelSeries Arctis Nova 3X (USB `1038:226d`) through its USB dongle. It reads the battery, the charge, the mute switch of the mic, the audio mode (2.4 GHz or Bluetooth) and the ChatMix wheel. It sends status queries to the dongle. With a mix dial, it also sends `49 01`, which turns the software ChatMix on. The dongle does not save it, so tally sends it again at each open of the dongle and each connect of the headset. tally changes no other setting of the headset.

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
| `output` | | The id of the key of the headset's audio setup. The key needs a `status`. |
| `mic` | | The ids of the mic key and the mic dials. The list has at most one key. A mic dial needs the mic key. It needs `output`. The mute switch of the headset works with `output` only; `mic` adds the faces and the refused presses of these slots. |
| `mix` | | The id of a balance dial that the ChatMix wheel sets. The dial needs a `turn` and a balance panel. |
| `batteryLow` | `25` | At or below this percent, the battery is amber. It needs `output`. |
| `batteryCritical` | `12` | At or below this percent, the battery is red. It must not be more than `batteryLow`. It needs `output`. |
| `chat` | `"left"` | The side of the balance panel that is the chat. The other side is the game. It needs `mix`. |
| `pauseMedia` | `false` | `true`: pause the media when the headset goes to Bluetooth mode, and play it again when it comes out of it. It needs `output` and the media module. See below. |
| `autoSwitch` | | `{"on": <action>, "off": <action>}`: the actions to run when the headset becomes usable and when it turns off. An action has a form of a key's `press`. Give one or both. See below. |

The headset gives the `headset` source too. Its state is `none` (no dongle), `off`, `on` or `bluetooth`. Its fields are `battery` (percent), `charge` (`charging`, `plugged` or `battery`), `mic` (`live` or `muted`), and `game` and `chat` (the ChatMix wheel), when the headset told them.

tally follows the dongle only when the file has a `headset` section or uses the `headset` source. Without the dongle, the state is `none`, and tally writes nothing to the journal.

**The output key.** Its status tells if the headset is the active setup: any state but `default` means active. The key shows:

- The headset on: the face of the state, with a battery badge in the top-right corner. The badge shows the charge as four pips, and a bolt while it charges. The percent follows the state word, as ACTIVE · 66%. At `batteryLow` the badge and the percent are amber, and at `batteryCritical` red.
- Bluetooth mode: blue, with the word BLUETOOTH and the Bluetooth rune. It is light blue when the setup is active, and dark blue when not. In Bluetooth mode the mic of the dongle sends no sound, so the colour is a warning.
- The headset off or out of range: dim, with the word OFF.
- No dongle, or no access to it: the face of the state only.

**Pause the media.** With `"pauseMedia": true`, while the headset is the active setup:

- When the headset goes to Bluetooth mode, tally pauses the active player if it plays, with the action `media.pause-playing`. This is the player of playerctld, as for the media key. tally does not change the audio setup.
- When the headset comes out of Bluetooth mode and is still the active setup, tally plays that player again, with the action `media.resume`. It does this only if its pause still holds: the same player is the active one, and it stayed paused.
- If you play the player in the meantime, if another player becomes the active one, if another setup becomes active, or if the headset goes off, tally forgets its pause. It never plays a player that it did not pause.
- The power of the headset does not pause or play. A headset that goes off or out of range, or comes on again, does not change the player.

tally writes one line to the journal at each pause and each return.

**Switch the setup.** With `autoSwitch`, tally runs an action when the headset turns on or off:

- When the headset becomes usable, tally runs `on`. Usable means on, linked to the dongle, and not in Bluetooth mode. It does this also when you chose another setup by hand.
- After a connect, tally waits until the headset tells its mode. A headset that comes on in Bluetooth mode does not switch. When it leaves Bluetooth mode, tally runs `on`.
- When the headset goes to Bluetooth mode, tally does not switch.
- When the headset turns off or goes out of range, tally runs `off`, in any mode. It does this also when the device of the other setup is not there.
- tally runs `on` also when the headset is already the active setup. The action then does nothing.
- A plug or an unplug of the dongle does not switch. The state at the start of tally does not switch.
- After the action, the keys and dials that refresh on `audio`, and the output key and the `mic` slots, run their status again.
- tally writes one line to the journal for each switch, with the reason. An action that fails shows FAILED on the output key.

**The mic key and the mic dial.** While the headset is the active setup, the switch on the headset wins:

- When you mute the mic on the headset, tally also mutes the default input. The key is red with the word HEADSET and a small headset.
- When you unmute the mic on the headset, tally also unmutes the default input, also after a mute from the deck. So one push on the headset always makes you live.
- While the headset mutes the mic, a press of the mic key or the mic dial does nothing. The key shows the FAILED face for 1.5 s, with PRESS ON HEADSET in place of FAILED, and the headset icon.
- In Bluetooth mode, the key is blue with the word BLUETOOTH and the Bluetooth rune. The mic of the dongle then sends no sound.
- With the headset off, the key is dim with the words NO MIC.

**A press of the output key.** When the dongle tells that the headset cannot play, a press does not switch the setup:

- The headset is off or out of range: the key shows the FAILED face for 1.5 s, with HEADSET OFF in place of FAILED, and the crossed-out headset.
- The headset is in Bluetooth mode: the key shows the FAILED face for 1.5 s, with BLUETOOTH in place of FAILED, and the Bluetooth rune.
- A press that tally refuses looks like a failure: the dark face, the amber border, and the reason in amber. The reason gets smaller to fit on one line.
- With no data from the dongle (no dongle, or no access to it), a press switches as before. So a fault of the dongle does not stop the switch.

tally acts only on a change of the switch that it sees. A headset that comes on with the switch open does not unmute the input. When the headset becomes the active setup while its switch mutes the mic, tally mutes the input. With another setup active, the mic key works as usual.

tally sets the mute of `@DEFAULT_SOURCE@` with the action `audio.mute-input` or `audio.unmute-input`.

**The mix dial and the ChatMix wheel.** Put the id of a balance dial in `mix`. The dial needs a `turn` and a balance panel. Hold the wheel of the headset for 2 s to put it in ChatMix mode. The wheel then has one axis: at one end the chat is off, in the middle both are at 100 %, and at the other end the game is off. tally sets the dial to the position of the wheel:

- The chat is the `chat` side of the panel (left by default), and the game is the other side. So the middle is the centre, 0. The chat at 30 % is the left side at 30 %, a position of -70.
- At each move of the wheel, tally runs the turn command once, with a step of the distance from the position on the panel to the new position. A left turn must raise the position (move the marker to the left), and a right turn lower it. The panel shows the new position at once. Moves in a burst merge, as dial turns do.
- The dial still turns as before. The next move of the wheel wins, so the dial can jump.
- tally acts only on a move of the wheel. The position at a connect, and the position in the status of the dongle, do not move the dial: tally cannot know if the wheel is in ChatMix mode. The headset has no command to set the wheel, so the dial cannot move the wheel.

**Access.** The dongle's hidraw nodes belong to root. Give them to the user at the seat with a udev rule. On NixOS:

```nix
services.udev.extraRules = ''
  SUBSYSTEM=="hidraw", ATTRS{idVendor}=="1038", ATTRS{idProduct}=="226d", TAG+="uaccess"
'';
```

The rule must come before `73-seat-late.rules`, so the priority of its file must be 70 or less. NixOS puts `extraRules` in `99-local.rules`, which is too late. Use a package with a rules file, for example `lib/udev/rules.d/70-arctis.rules`, in `services.udev.packages`. Unplug the dongle and plug it in again after the change.

Without access, tally writes one line to the journal and goes on. The headset faces then do not show.

### Moved in version 2

Version 2 changed these fields. `tally check` tells the new form of each one, as `moved; use ...`.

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
| no `sleep`: the deck slept with the display | `"sleep": {"source": "display", "state": "off"}`. `tally check` cannot tell this one: a file with no `sleep` is correct, and its deck never sleeps. |
| `"sleep": {"enabled": false}` | no `sleep` |
| `"recording": true` on a key | `"audio": {"recording": [<the key's id>]}`. See [The `audio` section](#the-audio-section). |
| `"needs": {...}` on a key | `"audio": {"needs": {<the key's id>: {...}}}` |
| `"kind": "atem-fade-to-black"` | a plain key with `"status": {"source": "atem"}` and `"press": {"action": "atem.fade"}`. See [The ATEM](#the-atem). |
| `"kind": "camera"` | a plain key with an `id`, the `camera` source and actions, and the key's camera in the `camera` object. See [The camera key](#the-camera-key). |
| `"host"` on a key | `"atem": {"switchers": {"<name>": {"host": ...}}}` at the top of the file |
| `"power"` and `"device"` on a key | the key's entry in the `camera` object |
| `"power": {"refresh": [{"interval": 30}]}` | `"power": {"every": "30s"}` |
| `"headset": {"role": "output", ...}` on a key | `"headset": {"output": <the key's id>, ...}` at the top of the file, with `pauseMedia`, `autoSwitch`, `batteryLow` and `batteryCritical`. See [Headset](#headset). |
| `"headset": {"role": "mic"}` on a key or a dial | `"headset": {"mic": [<the ids>]}` |
| `"headset": {"role": "mix", "chat": ...}` on a dial | `"headset": {"mix": <the dial's id>, "chat": ...}` |
| any other `kind` | not there: a key has no `kind` |

## Configuration mode

The configuration mode lets you tune the theme (also its preset and its colours), the key area and the brightness on the deck. The keys show your real faces, and they change as you turn a dial.

### Enter and leave

- To enter, push dial 1 and dial 4 together. Push the second dial less than 0.4 s after the first.
- To save and leave, push dial 1 and dial 4 together again, and release them.
- To discard the changes of this session and leave, hold dial 1 and dial 4 for 2 s.
- With no input for 2 minutes, tally saves and leaves.
- When the deck goes away, or tally stops, tally saves and leaves.

Dial 1 and dial 4 run their `press` command when you release them, not when you push them. So the chord does not mute the mic or pause the music. A tap on the panel still acts at once.

In the mode, no command of the config runs. The keys do not run their commands.

### The controls

The LCD strip shows one level of the menu above each dial:

| Dial | Panel | Turn | Press |
|---|---|---|---|
| 1 | SETTINGS: the sections | Selects the section | Goes to the next section |
| 2 | The settings of the section | Selects the setting | Goes to the next setting |
| 3 | The value | Changes the value | Resets a number or a colour to the config's value; selects the next value of a choice |
| 4 | A sample panel | Selects Level, Mix or Now playing | Goes to the next sample |

In the Colours section, dial 3 and dial 4 do other things. See [Colours](#colours).

- A turn stops at the first and the last item, and at the bounds of a value. It does not wrap. The hue in the Colours section is the only exception. A press goes to the next item, and wraps from the last to the first.
- An amber dot marks a setting, or a section, with a value that is not the config's value.
- Panel 3 shows "was" and the config's value when the value is different. The tick on the bar is the config's value.
- tally refuses a value that is out of bounds, or that makes the parts not fit. The value stays at the last good value, and panel 3 shows the reason in amber for 1.5 s.
- A tap on a panel is the same as a press of its dial.

The sections:

- **Theme**: Preset and Live style. Preset selects `native` (Native), `night` (Night ink) or `colours` (Colours). The keys and the strip change at once. Live style is Fill or Outline. When you change the preset, a live style that you did not set follows the preset. This section is first, so dial 3 changes the preset when the mode starts.
- **Keys**: Zoom, then every value of `theme.key`. Zoom changes the icon size, the label sizes, the state word size and the spaces between them together, from 70 % to 140 %. It starts at 100 % each time. tally saves the values that it sets, not the zoom.
- **Panels**: every value of `theme.panel`.
- **Now playing**: every value of `theme.panel.nowPlaying`.
- **Blink**: On time and Off time, the values of `theme.blink`. The blinking keys keep their blink in the mode, so you see the new rate at once. With Test pattern on, no key blinks.
- **Gestures**: Long press, Double tap and Ring from, the values of `theme.gestures`. The keys do not run commands in the mode, so the new times apply when the mode ends.
- **Key area**: the inset, offset x and offset y, and Test pattern. With Test pattern on, the keys show the test pattern of `tally calibrate` in the key area, and panel 4 shows the panel test pattern: the bands at the edges, the level and balance padding in white, and the now-playing padding in blue.
- **Colours**: every value of `theme.colors`, in the order of the table. See [Colours](#colours).
- **Deck**: Brightness, Compare and Reset all. Compare shows the config's values (Nix) or your edited values. Reset all sets every value back to the config's value.

### Colours

In the Colours section, dial 2 selects the colour: a key tone or a colour of the strip. Each row shows a chip of the colour.

| Dial | Panel | Turn | Press |
|---|---|---|---|
| 3 | PALETTE: Nix, 18 swatches and Custom, with chips | Selects the colour. It stops at the ends. | Resets the colour to the config's value (Nix) |
| 4 | TUNE: a sample band, then bars for H, S and L | Changes one channel and makes the colour Custom | Selects the next channel: H, S, L, then H again |

- The palette is Green, Light green, Teal, Cyan, Blue, Navy, Indigo, Violet, Magenta, Red, Coral, Orange, Amber, Yellow, White, Grey, Graphite and Black.
- Custom is the last colour that dial 4 made. Before you tune with dial 4, Custom is the colour that showed when the mode began. For example, Custom of Active starts at its green. Select Custom and turn dial 4 to tune from there.
- One tick changes the hue by 2°, and the saturation or the lightness by 1 %. The hue wraps from 359° to 0°. The saturation and the lightness stop at 0 % and 100 %.
- The channel that a turn changes is in amber.
- The sample band shows a small copy of what uses the colour: a key in the tone, or the bar of the strip. It also shows the contrast ratio, for example 8.6:1. For a key tone, the tag shows the ink that tally set: INK DARK or INK LIGHT. For other colours, the tag shows the colour as `#RRGGBB`.
- The keys show a change at once.

### Compare with the config

To compare your edits with the config, hold any key. While a key is down, the deck shows the config's values: the faces and their colours, the key area, the brightness and the sample panel. Release the key to see your edits again. For hands-free compare, use Compare in the Deck section. While the deck shows the config's values, the panels show an amber NIX tag. A change of another setting first goes back to your edits. Compare never changes a value.

### Where tally saves the values

tally saves only the values that are not the config's values. It writes them to `$XDG_STATE_HOME/tally/theme.json` (by default `~/.local/state/tally/theme.json`), in the shape of the config. It writes a changed preset by its name, with the colours and the live style that the preset does not give. At start, tally reads this file on top of the config, with the same checks. If the file is not correct, tally writes one line to the log and ignores the file.

To keep the values in your config:

1. Run `tally theme --config FILE`. It prints the saved values as JSON.
2. Copy the values into your config. With Nix, copy them into `services.tally.settings`.
3. Run `tally theme --reset` to remove the file.

## Example: Dan's desk

This is the layout of the deck on dan-desktop, in [`examples/desk.json`](examples/desk.json). nix-config's `hosts/dan-desktop/stream-deck.nix` writes it. Its commands are small scripts on that machine. The top row is the sound and the camera. The bottom row is the media keys. Below, the dials go from the mic to the music, so the mix's music side is next to what plays.

| Key | Press | Shows |
|---|---|---|
| 0 Mic | `deck-audio source toggle` | LIVE (green word), or MUTED (red). It is a [headset](#headset) mic key. It shows [the programs that record](#the-programs-that-record), and NO MIC when [the Vocaster is not there](#a-mic-that-is-not-there). |
| 1 Speakers | `deck-setup-press Speakers` | ACTIVE (green) when `deck-output-status` prints `Speakers live`, MUTED (red) for `Speakers muted`, else READY |
| 2 Headset | `deck-setup-press "Arctis Nova 3X"` | the same, for `Arctis Nova 3X`. It is the headset's output key: its power switches the setup, and it pauses the player. |
| 3 Camera | a [camera key](#the-camera-key): `studio video on\|off`, and the ATEM `studio` at 10.0.0.227 | OFF, READY, LIVE or FTB, from `studio video status` every 30 s, the ATEM, and the programs that use the ATEM Mini Pro camera |
| 4 Previous | `playerctl --player playerctld previous` | |
| 5 Media | `playerctl --player playerctld play-pause` | a [media key](#the-media-key): the source, the state, and the cover behind them |
| 6 Next | `playerctl --player playerctld next` | |
| 7 | | nothing |

| Dial | Turn | Press | Panel |
|---|---|---|---|
| 0 Mic | `deck-audio source up\|down 2` | `deck-audio source toggle` | level, with LIVE. It is the headset's mic dial. |
| 1 Volume | `deck-audio sink up\|down 2` | `deck-audio sink toggle` | level |
| 2 Mix | left: `audio-mix voices 5`, right: `audio-mix music 5` | `audio-mix reset` | balance: Voices, Music. The headset's ChatMix wheel sets it. |
| 3 Now playing | seek 5 s a tick: `playerctl --player playerctld position 5+\|5-` | play-pause | now playing, from the `media` source |

Its deck has a key area of `{"inset": 4, "offset": {"x": -4, "y": -4}}`.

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

The media key is the one in [The media key](#the-media-key), with the id `media`.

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
| `deck-output-status` | `Speakers live`, `Arctis Nova 3X muted`, ... |
| `studio video status` | `on` or `off` |

## Calibrate the key area

On some decks, the screen under the key caps is not centred. Then the faces look off centre. The key area moves the face and makes it smaller, so that it sits in the middle of the cap.

- `inset`: the pixels to remove from each side of the key image. The face is 120 − 2 × `inset` pixels square. tally lays out the face at that size: the icon, the text and the corners are all made for it.
- `offset.x`, `offset.y`: the pixels to move the face. A negative `x` moves it to the left. A negative `y` moves it up. Each must be from −`inset` to `inset`, so the face stays in the key image.
- All else in the key image is black.

The default is `inset` 0 and offset 0: the face fills the key.

To find the values:

1. Stop the tally service: `systemctl --user stop tally`.
2. Run `tally calibrate --config ~/.config/tally/config.json`. Each key shows the test pattern: bands of 2 px from each edge (red, orange, yellow, green, blue, white), dark grey inside, and a white cross at the centre.
3. Look at the keys from where you sit.
4. Turn the first dial (left) to move the pattern left or right.
5. Turn the second dial to move the pattern up or down.
6. Turn the third dial to change the inset. Increase it until the red band shows on all four sides.
7. Stop when the bands show the same on each side and the cross is in the centre of the cap.
8. Press Ctrl-C. tally prints the `keyArea` to use.
9. Put that `keyArea` in your config. Start the service again.

You can also give the values: `tally calibrate --inset 3 --offset-x -3`. Add `--out DIR` to write the pattern to `DIR/calibrate.png` and not use the deck.

On dan-desktop, the screen sits to the right and low. Its key area is `{"inset": 4, "offset": {"x": -4, "y": -4}}`: a face of 112 px at x 0 to 111 and y 0 to 111.

## The design

The tokens are in [`internal/theme`](internal/theme). `theme.Defaults()` gives the sizes, and the `theme` object of the config changes them (see [Theme](#theme)). The approved mockup drew a key at 182 px. A real key is 120 px. `theme.Original()` gives the first sizes: the mockup scaled by 120/182, with a larger label and state word. The defaults are larger again. They were tuned on the deck with the [configuration mode](#configuration-mode), so the text is easy to read on the 14 mm key and on the LCD strip.

- Font: Barlow Condensed, 500, 600 and 700. Labels in capitals, letter spacing 0.04 em.
- Icons: 24-unit stroke icons, stroke 2, round caps and joins. Play, previous and next are filled.
- The LCD: background `#050506`, separators `#1E1F22`, text `#F4F4F5`, muted `#A5A8AE`, track `#26282C`.

tally draws each face as SVG and makes pixels with its own rasterizer in pure Go ([`internal/render/raster`](internal/render/raster)). It loads only the fonts in the binary, so a face looks the same on every machine.

## Development

tally is written in Go. [mise](https://mise.jdx.dev) pins the Go toolchain. [`./run`](run) holds every build command, so CI runs the same commands as you do.

```sh
mise install
./run check     # gofmt, go vet (also for Windows), a macOS build, the allowed modules, and the release.json test
./run test      # the tests, with -race
./run render    # draw examples/desk.json to dist/render
./run build     # one binary for this machine, in dist/tally
./run release   # the release binaries, unit and checksums, in dist/release
```

The race detector needs a C compiler. On NixOS, `./run test` gets one with `nix shell nixpkgs#gcc`. The MPRIS and display tests start a private `dbus-daemon`. Without one, they skip.

To run from the source, use `go run . --config FILE`.

The tests compare the drawings with the files in [`testdata/golden`](testdata/golden). These files come from the TypeScript version of tally, before the port to Go. They use the first sizes, so these tests draw with `theme.Original()`, not with the defaults. [`docs/architecture.md`](docs/architecture.md) gives the pixel rule.

[`testdata/render`](testdata/render) holds the files of `tally render --faces` on `examples/desk.json`, with the defaults. Go writes them. When a face changes on purpose, run `mise exec -- go test ./internal/cli -run TestRenderParity -update`. Look at the new PNG files before you commit them.

[`docs/deck.png`](docs/deck.png) is the `deck.png` of `./run render`. When the design changes, run `./run render` and copy `dist/render/deck.png` to `docs/deck.png`.

### Releases

Every green push to trunk is a release. Its version is `MAJOR.COMMITS.RUN`: the major from [`MAJOR`](MAJOR), the commit count of trunk, and the CI run number. A local build has a timestamp in place of the run number.

The CI workflow tests, builds the binaries once, checks the flake with them, and then publishes them. The release tag is on a child commit of the trunk commit. That commit adds `nix/release.json`, with the version and the URL and hash of each binary. The flake reads that file, so only a release tag has a package.

### Architecture

The binary is static (`CGO_ENABLED=0`). It reads the deck over hidraw, and speaks the PulseAudio protocol and D-Bus itself. The fonts are in the binary. The Nix package installs the release binary as it is, so Nix runs the binary that CI tested.

| Package | What it does |
|---|---|
| `main.go` | Calls `cli.Main` with the wiring of `internal/app`. |
| `internal/app` | The wiring of the `tally` binary: every standard module of a system, in order, with the drivers of that system. One file for each system. |
| `internal/cli` | The commands: the daemon, `check`, `render`, `calibrate` and `theme`. It reads and writes the saved values of the configuration mode. It takes the wiring (`cli.System`) and knows no module. |
| `internal/config` | Reads and checks the layout. |
| `internal/engine` | The loop of the daemon. One goroutine owns all the state of the keys and dials, of the configuration mode and of the sleep. Commands and timers post their results to it. |
| `internal/core`, `internal/module` | The contracts between the engine and the modules: sources, actions, topics, the composite actions and the lanes. |
| `internal/modules/command` | The command module: the `exec` action, a status from a command, and the `follow` trigger. |
| `internal/modules/audio` | The audio module: the `audio` trigger, the `audio.recording` and `audio.needs` sources, the mute of the input, and the `audio` section. |
| `internal/modules/media`, `internal/modules/display` | The media and display modules: their sources, triggers and actions. |
| `internal/modules/atem` | The ATEM module: the `atem` source and the `atem.fade` action, the fade state machine, and the lanes of the switchers. |
| `internal/modules/camera` | The camera module: the `camera` source, its actions and the overlay of the camera key. |
| `internal/modules/headset` | The headset module: the `headset` source and section, its rules (the auto switch, the mute switch, the ChatMix wheel, the pause of the media), and the overlays and guards of the output and mic keys. |
| `internal/driver/...` | The drivers of the modules: PulseAudio (`pulse`), MPRIS and GNOME's Mutter on D-Bus, the ATEM protocol for fade to black (`atem`), which program uses a camera (`camuse`, PipeWire and `/proc`), and the Arctis Nova 3X dongle over hidraw (`arctis`). |
| `internal/render` | Makes the SVG of each face and panel. `render/sfnt` reads the fonts, `render/textwidth` measures text, and `render/raster` makes the pixels. |
| `internal/jpeg444` | The JPEG encoder for the deck. |
| `internal/surface` | The deck adapter: finds the deck, draws the images and reads the keys, dials and strip. |
| `internal/streamdeck` | The Stream Deck + protocol over hidraw. |
| `internal/art` | The cover cache. |
| `internal/theme`, `internal/fonts` | The design tokens, the icons and the fonts. |

The engine, the config and the render packages do not run commands, and use no D-Bus, HID or network. All packages build for Windows and macOS. `./run check` checks this. `TestModuleIndependence` checks the import rules of [`docs/architecture.md`](docs/architecture.md).

### Library level

The `tally` binary is the config level: one app with every standard module, and the JSON config chooses which modules mount. The library level is your own `main.go`. It gives `cli.Main` your own list of modules.

[`examples/avdeck`](examples/avdeck) is a small example: the start of the AV deck on a Raspberry Pi. It has the command module only, and marked slots for the Denon, CEC and IR modules. Run it as the `tally` binary:

```sh
go run ./examples/avdeck check --config examples/avdeck/layout.json
```

To remove a module, delete its package and its line in each wiring file.

Only two modules outside the standard library link: `github.com/godbus/dbus/v5` (pinned at v5.1.0, because v5.2 needs `golang.org/x/sys`) and `github.com/jfreymuth/pulse`. `./run check` fails if another module links. The renderer uses the standard library only.

## Licence

MIT. The Barlow fonts in [`internal/fonts/`](internal/fonts/) are by The Barlow Project Authors, under the [SIL Open Font License 1.1](internal/fonts/OFL.txt).
