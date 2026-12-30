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
| `sources` | An object from a source id to its controls. The order is the order of the test. |
| `sources.<id>.label` | The name on the controls block. The default is the id. |
| `sources.<id>.when` | The strip shows these controls while the source has the state. |
| `sources.<id>.controls` | A list of controls. Each has a `name`, a list of `blocks`, and an optional `note`. |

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
- **A list dial** shows 8 tiles of the same size. The first turn shows the item now.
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
