# Strip controls

The `strip` section puts controls on the touch strip of a Stream Deck +.
The controls follow the source that is live.
This is a core feature. It needs no module.

`examples/avdeck/layout.json` uses all of it.

## The grid

The strip has a grid of 8 units. Each unit is 100 px wide.
Each dial has 2 units above it.

- A block is 1, 2, 4 or 6 units wide (`span`).
- A block of 2 units or more starts at the edge of a dial: unit 1, 3, 5 or 7.
- The blocks fill the grid from the left. They need not fill all 8 units.
- `tally check` refuses a layout that breaks these rules. The message tells the cause.

A tap runs the block under the finger.

## The `strip` section

```json
"strip": {
  "change": "slide",
  "dials": true,
  "sources": {
    "bluray": {
      "label": "Blu-ray",
      "when": {"source": {"source": "key", "args": ["Blu-ray"]}, "state": "live"},
      "controls": [
        {"name": "Transport", "blocks": [
          {"kind": "controls", "span": 2},
          {"label": "Play", "icon": "play-pause", "press": {"action": "cec.key", "args": ["bluray", "play-pause"]}}
        ]}
      ]
    },
    "idle": {"controls": [{"name": "Nothing live", "blocks": [
      {"kind": "text", "span": 4, "caption": "Nothing live", "text": "Push an input key above"}
    ]}]}
  }
}
```

| Field | What it is |
|---|---|
| `change` | `"slide"` (default): new controls slide in. `"none"`: new controls show at once. |
| `dials` | `true` adds the controls "Dials" before the first controls of each source. See below. The default is `false`. |
| `sources` | An object from a source id to its controls. The order is the order of the test. |
| `sources.<id>.label` | The name on the controls block. The default is the id. |
| `sources.<id>.when` | The strip shows these controls while the source has the state. |
| `sources.<id>.controls` | A list of controls. Each has a `name`, a list of `blocks` or a `dpad`, and an optional `note`. |

tally tests the sources in order. The first source whose `when` holds wins.
A source with no `when` is the fallback. Put it last.

`note` is free text for the reader of the config. tally ignores it.
Use it to mark a command that is not tested.

## Block kinds

`kind` is `button` by default.

| Kind | Fields | A tap |
|---|---|---|
| `controls` | none | Shows the next controls of the source. |
| `button` | `icon`, `label`, `press` | Runs `press`. |
| `cycle` | `label`, `status`, `values`, `press` | Runs `press` with the value after the value now. |
| `choice` | `label`, `status`, `values`, `press` | Runs `press` with the value under the finger. |
| `text` | `caption`, `text` | Nothing. |
| `status` | `items` | Nothing. |

Each block also has `span` and `note`.

- `values` is a list of 2 to 6 values. A value is a string or `{"value": ..., "label": ..., "color": "#RRGGBB"}`.
- `press` of a cycle or a choice can use `{value}`, such as `{"action": "denon.raw", "args": ["MS{value}"]}`.
- `items` of a status block is a list of 1 to 6 items: `{"label", "status", "states"}`. A state gives the word (`sub`) and the colour of the dot (`tone`).

When an action fails, the block shows a warning border.

## The Dials controls

With `"dials": true`, each source has the controls "Dials" one step before its first controls.
The strip then shows the small panels of the dials: the volume, the list of inputs and the brightness.
The dials and the taps then act as on a deck with no strip controls. A turn shows no big view.
A source starts on the controls after "Dials". `controls.first` also goes there.

## The D-pad

A controls with `dpad` gives two dials to the navigation of a device:

- Dial 3: a turn steps up and down. A push is OK.
- Dial 4: a turn steps left and right. A push is Back.

A turn to the right steps down or right. The strip labels the two dials.
When other controls show, the two dials do their usual work again.

```json
{"name": "D-pad", "dpad": {
  "up": {"action": "ir.send", "args": ["sky", "up"]},
  "down": {"action": "ir.send", "args": ["sky", "down"]},
  "left": {"action": "ir.send", "args": ["sky", "left"]},
  "right": {"action": "ir.send", "args": ["sky", "right"]},
  "ok": {"action": "ir.send", "args": ["sky", "ok"]},
  "back": {"action": "ir.send", "args": ["sky", "back"]},
  "rate": 4}}
```

| Field | What it is |
|---|---|
| `up`, `down`, `left`, `right`, `ok`, `back` | The action of each step. All six are necessary. |
| `rate` | The most steps a second that go to the device. 0.5 to 50. The default is 4. |

The steps follow the rule of [`av-control.md`](../av-control.md), "Navigation steps":

- A step goes at once if the rate lets it. Faster steps wait in a queue.
- When the dial stops for 250 ms, every step that waits drops.
  A turn the other way, a push, or other controls also drop them.
- The journal gives each step that goes, and the number of steps that drop.
  Use these lines to measure the rate of a device.

## The controls dial

Two built-in actions move through the controls:

| Action | What it does |
|---|---|
| `controls.next` | Shows the next controls. `"-1"` shows the previous controls. |
| `controls.first` | Shows the first controls of the source. |

```json
{"id": "controls", "directions": {"left": "-", "right": "+"},
 "turn": {"action": "controls.next", "args": ["{direction}{step}"]},
 "press": {"action": "controls.first"}}
```

## Big views

A dial with `big` shows a large view over all of the strip when you turn it or push it.

```json
"big": {"holdMs": 2000, "detail": "{db} dB", "hint": "Push: mute", "icon": "bulb"}
```

| Field | Default | What it is |
|---|---|---|
| `holdMs` | 2000 | The view closes this time after the last turn. 500 to 60000. |
| `detail` | none | A small line under the bar. It can use the fields of the state. |
| `hint` | none | A small line at the right, such as "Push: mute". |
| `icon` | none | An icon beside the value. |

The dial needs a level panel or a list.

- **A level dial** shows the value as a percentage and a wide bar.
- **A list dial** shows 4 tiles of the same size, each 2 units wide. The first turn shows the item now.
  Each next turn moves the highlight. The row moves one tile at the edge, and wraps round in the two directions.
  A grey line shows where the last item joins the first.
  "NOW" and a white bar mark the item of the source. A green dot and "LIVE" mark a live item.
  A push selects the highlighted item. At the end of the hold time, the view selects the highlighted item if it is not the item now.

A tap on the strip closes the view. It does not select.
The turn or push of another dial closes the view.

A list can have static items:

```json
"list": {"source": "denon.input", "items": [{"value": "SAT/CBL", "label": "Sky"}, {"value": "BD", "label": "Blu-ray"}], "select": ...}
```

## The work queue

When `theme.strip.progress` is on, a key with more than one step shows a work queue on the strip.
The queue has a heading and a chip for each step. Steps that are done collapse into one chip.

| State of a step | What it means |
|---|---|
| waiting | The step did not start. |
| sending | The command goes to the device. |
| sent | The device took the command. tally checks the effect next. |
| checking | tally reads the device until it shows the effect, such as "warming". |
| done (tick) | The device shows the effect. |
| no check | The command went, but the device cannot tell its effect. |
| failed (cross) | The step failed. The chip gives the reason. |

- These steps check their effect: `denon.power`, `denon.input`, `cec.on`, `cec.standby`, `cec.standbyAll` and `wait`.
- These steps have no check: `ir.send`, `ir.raw`, `cec.key`, `cec.raw`, and the other Denon commands.
- The key shows its state `running` until all the steps end.
- The queue closes 2 s after the last step is done.
- A failure stays on the strip until you touch it.

To make sure that a state holds at the end of a press, end the press with an `if`:

```json
{"if": {"source": {"source": "denon.input"}, "not": "SAT/CBL"},
 "then": {"action": "denon.input", "args": ["SAT/CBL"]}}
```

## The action log

The journal gives each step of a key with more than one step, as it goes:

```
Sky: denon.input SAT/CBL: sent
Sky: cec.on projector: checking: warming
Sky: cec.on projector: confirmed in 41.0 s
Sky: ir.send sky power: sent, no check
```

A failure has its own line, with the reason.

## Which view wins

1. A progress or an error of a key (the takeover).
2. A big view.
3. The controls.

## Key fields for the strip

- `title`: the heading of the progress on the strip, such as `"All off · Pi stays on"`. The default is the label or the id.
- The state `running`: the key shows it while its action runs, such as `{"sub": "…", "blink": true}`.

## Speed on the Pi

A slide draws a frame each 80 ms for 380 ms.
On the Raspberry Pi 4, one frame of the 4 parts takes about 60 ms.
If the slide is too slow, set `"change": "none"`.
