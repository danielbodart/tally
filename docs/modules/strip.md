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

A dial with no block over its 2 units shows its small panel, such as the volume.
A tap on that panel acts as a push of its dial.

## The `strip` section

```json
"strip": {
  "change": "slide",
  "quickAccess": true,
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
| `quickAccess` | `true` adds the controls "Quick access" before the first controls of each source. See below. The default is `false`. |
| `sources` | An object from a source id to its controls. The order is the order of the test. |
| `sources.<id>.label` | The name on the controls block. The default is the id. |
| `sources.<id>.when` | The strip shows these controls while the source has the state. |
| `sources.<id>.controls` | A list of controls. Each has a `name`, a list of `blocks` or a `navigation`, and an optional `note`. |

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
- `items` of a status block is a list of 1 to 6 items: `{"label", "status", "states"}`. A state gives the word (`sub`) and the colour of the dot (`tone`). The dot has the colour of the state word of a key in that tone, with the colours and the live style of the theme.

When an action fails, the block shows a warning border.

## Quick access

With `"quickAccess": true`, each source has the controls "Quick access" one step before its first controls.
"Quick access" has only the controls block over dial 1.
Thus the other dials show their small panels: the volume, the list of inputs and the brightness.
A source starts on the controls after "Quick access". `controls.first` also goes there.

The controls block shows the name of the source, the place of the controls, such as "2/4", and the name of the controls.
Above and below the name, it shows the names of the controls one turn back and one turn on.

## Navigation

A controls with `navigation` gives dials 3 and 4 to the navigation of a device:

- Dial 3: a turn steps up and down. A push is OK.
- Dial 4: a turn steps left and right. A push is Back.

A turn to the right steps up or right, as a turn to the right turns a level up.
The strip labels the two dials. Dial 2 has no block, so it shows its small panel.
When other controls show, the two dials do their usual work again.

```json
{"name": "Navigation", "navigation": {
  "up": {"action": "ir.send", "args": ["sky", "up"]},
  "down": {"action": "ir.send", "args": ["sky", "down"]},
  "left": {"action": "ir.send", "args": ["sky", "left"]},
  "right": {"action": "ir.send", "args": ["sky", "right"]},
  "ok": {"action": "ir.send", "args": ["sky", "ok"]},
  "back": {"action": "ir.send", "args": ["sky", "back"]},
  "rate": 4}}
```

| Field | What it does |
|---|---|
| `up`, `down`, `left`, `right`, `ok`, `back` | The action of each step. All six are necessary. |
| `rate` | The most steps a second that go to the device. 0.5 to 50. The default is 4. |

The steps follow the rule of [`av-control.md`](../av-control.md), "Navigation steps":

- A step goes at once if the rate lets it. Faster steps wait in a queue.
- When the dial stops for 250 ms, every step that waits drops.
  A turn the other way, a push, or other controls also drop them.
- The journal gives each step that goes, and the number of steps that drop, such as `Sky navigation: ir.send sky up: sent, no check`.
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
This is so in every controls. When the view closes, the strip shows the controls again, with the small panel of the dial.
The small panel does not move while the big view shows.

```json
"big": {"holdMs": 2000, "detail": "{db} dB", "hint": "Push: mute", "icon": "bulb"}
```

| Field | Default | What it is |
|---|---|---|
| `holdMs` | `theme.strip.holdMs` (2000) | The view closes this time after the last turn. 500 to 60000. |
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
When it is off, the queue shows only after a press fails, if `theme.strip.errors` is on.
The queue has a block for each task. A block is 2 units wide, the size of a tile of the input view.
The blocks go from left to right. 4 blocks fit on the strip.

A task is a `task` group of steps (see "Tasks" in the README), such as "Sky on".
A task can have a `hint`: what the user must do, such as "Press its power button".
While the task runs, the block shows the hint on its bottom line.
A step in no task is a task of its own, with the name of the step.
The steps of a task need not be alike: "Sky on" sends an IR code with no check, then waits until CEC says "on".

Each block shows the state of its task, a mark and its name. The first block also shows the title of the key.

| State of a task | What it means |
|---|---|
| waiting | No step of the task started. |
| running | A step runs, or tally reads the device until it shows the effect. The ring of a key that runs goes round the block. The journal tells what tally sees, such as "warming". |
| done (tick) | All steps ended well, and a step checked the effect. |
| done, "no check" | All steps ended well, but no step can check the effect. |
| skipped | The task did not run. |
| failed (cross) | A step failed. The block gives the reason. |

- These steps check their effect: `denon.power`, `denon.input`, `cec.on`, `cec.standby`, `cec.standbyAll` and `wait`.
- These steps have no check: `ir.send`, `ir.raw`, `cec.key`, `cec.raw`, and the other Denon commands.
- The test of an `if` does no work. A task in which no work ran does not show, such as a standby for a device that is off.
- The queue is a log of the press. From left to right on the strip, and from top to bottom on a remote, it has:
  1. The tasks that wait. The next one is nearest to the tasks that run.
  2. The tasks that run. The one that started last is first.
  3. The tasks that ended, also those that failed. The one that ended last is first.
- Tasks that start or end together, less than 0.1 s apart, have the order of the config.
- All tasks stay until the press ends. After a good end they stay for `theme.strip.holdMs` (2 s), and go together.
  The big views use the same hold time.
- After a failure they stay, and no time ends it. They go when a new press with more than one step starts on any surface,
  or when the source of the key becomes live after all.
- A touch or a push closes the queue on the strip, and does nothing else. A turn of a dial also closes it, and turns the dial.
  The queue comes back after `theme.strip.holdMs`, or when the big view closes.
  But a touch or a push closes a failure on the strip for good. The key keeps its mark, and a remote keeps its page.
- Each surface shows the same queue: the same tasks, in the same order, for the same time. A remote shows it as rows, and scrolls to the others.
- The queue shows one press. A new press with a queue stops the press of the old queue, if it still runs.
  So a second press of a key starts its steps again, and a press of another key stops a press that waits.
  The journal tells it: `Switch: stopped: a new press (Sky) took the work queue`.
- With more than 4 tasks, the strip shows the tasks that run, then a failure, then the next task that waits,
  then the tasks that ended last. If there are still free places, it shows more tasks that wait.
- The key shows RUNNING until all the steps end.
- When a step fails, the key shows its state `failed`. See "A failed press" below.

To make sure that a state holds at the end of a press, end the press with an `if`:

```json
{"if": {"source": {"source": "denon.input"}, "not": "SAT/CBL"},
 "then": {"action": "denon.input", "args": ["SAT/CBL"]}}
```

## A failed press

A key with the state `failed` shows it when its press fails.
The face has the failure look of the theme: the amber border, and the state word in amber.
A `sub` in the entry replaces the word FAILED. Give a short word.

```json
"states": {
  "failed": {}
}
```

The mark does not stop the deck: each input does its usual work.

- The mark of a press with a work queue stays as long as the queue: see "The work queue". No time ends it.
- The mark of a press with no work queue, such as a single action, goes at the next input: a key press, a dial push or turn, or a strip touch.
  With no input, it goes after `theme.strip.failMs`. The default is 120000 (120 s).

A key with no `failed` state shows the short failure face, for 1.5 s.
The states `running` and `failed` need no `status`. The state `running` also needs no entry.

A wait can give the reason for its failure, for the strip and the journal:

```json
{"wait": {"source": {"source": "cec.power", "args": ["switch"]}, "state": "on",
  "timeout": "120s", "every": "2s", "reason": "did not turn on in 120 s"}}
```

## The action log

The journal gives each step of a key with more than one step, as it goes:

```
Sky: denon.input SAT/CBL: sent
Sky: cec.on projector: checking: warming
Sky: cec.on projector: confirmed in 41.0 s
Sky: ir.send sky power: sent, no check
```

The lines give the steps, not the tasks.

A failure has its own line, with the reason.

## Which view wins

1. The work queue.
2. A big view.
3. The controls.

## Key fields for the strip

- `title`: the heading of the progress on the strip, such as `"All off · Pi stays on"`. The default is the label or the id.
- The state `running`: the key shows it while its action runs. With no entry, it is the word RUNNING in the colour `running`.
- The state `failed`: the key shows it after its action failed. See "A failed press".

## Changes of the controls

A turn of the controls dial changes the controls.
With `"change": "slide"`, the strip slides to the new controls in 380 ms.
With `"change": "none"`, the new controls show at once.

These rules apply to a slide:

- The slide is one movement of the strip. All the panels that change move up or down by the same amount, at the same time.
- The controls block over dial 1 does not move. Only its text changes: the name, the place (such as "2/4") and the names above and below.
- A panel with the same blocks in the old and the new controls does not move.
- A panel that shows the small panel of its dial in the two controls does not move.
- A panel that changes from blocks to the small panel of its dial, or back, moves with the others.
- A turn to the right brings the new controls in from below. A turn to the left brings them in from above.

Each frame is one image of the panels that change, from the first to the last.
The deck gets it in one write, so the panels cannot change at different times.
This is also true with `"none"`, for the big views and for the work queue.

## Speed on the Pi

A slide draws a frame each 40 ms for 380 ms: about 10 frames.
tally keeps the pixels of the old and the new controls during the slide.
Thus a frame only moves pixels and makes one JPEG.

On the Raspberry Pi 4, these are the costs (`BenchmarkSlideFrame` and `BenchmarkStripControls` in `internal/surface`):

| Work | Time |
|---|---|
| One frame of a slide over 3 panels (600 x 100) | about 8.5 ms |
| One panel from its view to the JPEG | about 8 ms |

The first frame of a slide also draws the new panels: about 25 ms for 3 panels.
When the deck takes the frames slower than they come, tally drops the old frames. The newest frame always shows.
If the slide is too slow, set `"change": "none"`.
