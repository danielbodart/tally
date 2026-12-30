# The Denon module

The `denon` module controls a Denon or Marantz AV receiver over its telnet protocol.
It gives the power, the input, the volume, the mute and the sound mode as sources.
It gives actions that change them.
It works on every system, because it needs only the network.

The facts about the protocol are in [`av-control.md`](../av-control.md), "Denon AVR-X2300W".

## The section

The `denon` object at the top of the file names the receivers:

```json
"denon": { "receivers": { "playroom": { "host": "playroom-avr.lan" } } }
```

| Field | Value |
|---|---|
| `host` | The name or the IP address of the receiver. Needed. |
| `port` | The telnet port. The default is `23`. |

The id (`playroom`) names the receiver in the sources and the actions.
The id is also the device lane of the receiver: two commands to one receiver never overlap.
Other modules that use the same id share this device lane. So a CEC or IR command to the same device waits for a Denon command, and the other way around.

Set **Network Control** to "Always On" in the menu of the receiver.
Without it, the receiver does not answer in standby.

## One client only

The receiver accepts one telnet client only.
While another program has the connection, the receiver refuses tally, or drops it.
tally then shows the state `offline` and tries again: after 1 s, then after twice the last wait, up to 30 s.
The log gives the failure one time.

## Sources

Each source takes the id of a receiver as its first argument.
Leave the id out when the section has one receiver.
Each source has the state `offline` when tally has no connection.

| Source | State name | Fields |
|---|---|---|
| `denon.power` | `on`, `standby` or `offline` | |
| `denon.input` | The code of the input, for example `SAT/CBL` | `code`, `label` (the name of the input in the receiver), `index` (its place in `denon.inputs`), `power` |
| `denon.live <code>` | `live`, `idle`, `standby` or `offline` | `code`, `label`, `input` (the code of the input now) |
| `denon.volume` | `on`, `muted`, `standby` or `offline` | `level`, `volume`, `db`, `max`, `muted` |
| `denon.inputs` | `ready`, `loading` or `offline` | `count`, `code.<i>`, `label.<i>`, `index`, `input` |
| `denon.sound-mode` | The sound mode, for example `STEREO` | `mode` |

- `denon.live` is the source of an input key. The state is `live` when the receiver is on and has this input.
  The state is `idle` when the receiver is on and has another input.
  In standby the receiver keeps its last input, so the state is `standby`, not `live`.
- `level` is the volume as a percent of the maximum (`MVMAX`). A `level` panel shows it.
  `volume` is the number of the receiver, from 0 to 98, in steps of 0.5. `db` is `volume` minus 80.
- `denon.inputs` is the list of the inputs in use (`SSSOD`), with the names from the receiver (`SSFUN`).
  `i` starts at 0. `index` is the place of the input now.
  The list has no deleted inputs (`DEL`).
  The state is `loading` with no items until the receiver replies to `SSSOD`.
  An input that `SSFUN` does not name has a fixed name, for example `BT` is "Bluetooth".
  An input with no fixed name has its code as its label.
  The fields follow the list convention of a list dial. Set `"value": "code"` in the `list` of the dial. See "List dials" in the README.

## Actions

Each action takes the id of a receiver as an optional first argument, as the sources do.

| Action | Argument | Command |
|---|---|---|
| `denon.power` | `on`, `standby` or `toggle` | `PWON`, `PWSTANDBY` (all zones go to standby) |
| `denon.input` | The code of an input, for example `SAT/CBL` | `SI<code>` |
| `denon.volume` | `+N`, `-N` or a level, for example `45.5` | `MV<level>` |
| `denon.mute` | `on`, `off` or `toggle` | `MUON`, `MUOFF` |
| `denon.raw` | One command of the protocol, for example `MSSTEREO` | The command |

- After the command, the action sends the query of the value that it changed: `PW?`, `SI?`, `MV?`, `MU?` or `MS?`.
  The value from the receiver always wins.
- `denon.volume` and `denon.mute` show their change at once. So a fast turn of the volume dial adds up.
  When the receiver ignores a command, for example a volume command in standby, the dial shows the old value again.
  These actions end when tally writes the query. They do not wait for the reply.
- `denon.power` and `denon.input` show no change of their own. Their state always comes from the receiver.
  The action waits until the receiver tells the new state.
  If no confirmation comes in 1 s, the action sends the command and the query again.
  After 10 s, the action fails, and the state stays the state of the receiver.
  The reason: after `PWON` from standby, the receiver ignores commands for a few seconds.
  In the first trial, `SIBD` right after `PWON` did nothing.
- `+N` and `-N` change the volume from the volume now. The volume stays from 0 to the maximum, in steps of 0.5.
- When tally has no connection, an action fails at once.
- tally waits 100 ms between two commands, and 1 s after `PWON`.
- `denon.raw` is the escape hatch for the commands that have no action.
  It sends the query too, when the command starts with `PW`, `SI`, `MV`, `MU`, `MS` or `ZM`.

## Example

An input key and a volume dial:

```json
{
  "label": "Sky",
  "status": { "source": "denon.live", "args": ["SAT/CBL"] },
  "press": { "then": [
    { "action": "denon.power", "args": ["on"] },
    { "action": "denon.input", "args": ["SAT/CBL"] }
  ] },
  "states": {
    "live": { "sub": "Live", "tone": "live" },
    "standby": { "sub": "Standby", "tone": "dim" },
    "offline": { "sub": "OFFLINE", "tone": "dim" }
  }
}
```

```json
{
  "panel": { "kind": "level", "label": "Volume" },
  "status": { "source": "denon.volume" },
  "press": { "action": "denon.mute", "args": ["toggle"] },
  "directions": { "left": "-", "right": "+" },
  "step": 1,
  "turn": { "action": "denon.volume", "args": ["{direction}{step}"] }
}
```

`examples/avdeck/layout.json` has the full AV deck.

## Not built yet

- The sound mode has no "next mode" action. Use `denon.raw` with a mode, for example `MSMOVIE`.
