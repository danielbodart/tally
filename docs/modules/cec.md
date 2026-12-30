# The `cec` module

The `cec` module reads and controls the devices on the HDMI bus with HDMI-CEC.
It uses the Linux kernel CEC API (`/dev/cec0` and the other adapters). It needs no cgo, no libcec and no `cec-client`.
On other systems, each source is `none` and each action fails.

`docs/av-control.md` gives the tested facts about the play room. This module follows its rules.

## The section

```json
"cec": {
  "adapter": "auto",
  "osdName": "tally",
  "every": "10s",
  "devices": {
    "projector": {"path": "0.0.0.0", "absent": "warming"},
    "denon": {"path": "1.0.0.0"},
    "sky": {"path": "1.1.0.0"},
    "bluray": {"path": "1.3.0.0"},
    "switch": {"path": "1.4.0.0"},
    "googletv": {"path": "1.5.0.0"}
  }
}
```

| Field | Default | What it is |
|---|---|---|
| `adapter` | `"auto"` | The path of the adapter, such as `"/dev/cec0"`. `"auto"` uses the first adapter with an HDMI link. |
| `osdName` | `"tally"` | The name that tally gives on the bus. 1 to 14 ASCII characters. |
| `every` | `"10s"` | The time between two power polls. 1 s or more. |
| `devices` | none | The devices, by id. |
| `devices.<id>.path` | | The HDMI path (the physical address) of the device, such as `"1.1.0.0"`. |
| `devices.<id>.absent` | `"absent"` | The state when the device is not on the bus. One of `absent`, `on`, `standby`, `warming`, `cooling`. |

- tally finds a device by its path. The logical addresses change when devices wake, so tally does not use them in the config.
- The id of a device is also its device lane. Two commands to one device never overlap, also from another module. For example, the IR module can use the lane `sky` too.
- The projector leaves the bus while it warms up. So give it `"absent": "warming"`.

## The sources

### `cec.power`

`{"source": "cec.power", "args": ["sky"]}` gives the power of one device.

| State | Meaning |
|---|---|
| `on` | The device is on. |
| `standby` | The device is in light standby. It is still on the bus. |
| `warming` | The device tells "standby to on". Or the device is not on the bus, and its `absent` is `warming`. A key shows RUNNING for it, with no entry in `states`. |
| `cooling` | The device tells "on to standby". |
| `absent` | The device is not on the bus. For the Sky puck and the Switch, this is deep standby. |
| `offline` | tally has no adapter, or the first scan did not end yet. |
| `none` | This system has no CEC. |

The fields are:

- `path`: the path of the device.
- `address`: the logical address now, in hex.
- `name`: the name that the device gives (its OSD name).
- `vendor`: the vendor id, in hex, if the device told it.
- `type`: `tv`, `record`, `tuner`, `playback`, `audio`, `switch` or `processor`.
- `active`: `true` when the device is the active source, else `false`.

### `cec.active`

`{"source": "cec.active", "args": ["sky"]}` is `active` when the device is the active source, else `inactive`. It is also `offline` or `none`, as above.

The active source is not reliable. A device does not always tell it. The Pi does not claim it. Use the input of the Denon for "live".

### `cec.adapter`

`{"source": "cec.adapter"}` tells if tally can use the bus. It takes no argument.

| State | Meaning |
|---|---|
| `ready` | The adapter has its HDMI link, and the first scan ended. The field `adapter` is its path, such as `/dev/cec0`. |
| `offline` | The adapter has no HDMI link, or the first scan did not end yet. The field `reason` tells why, if it is known. |
| `none` | This system has no CEC. |

## The actions

| Action | What it does |
|---|---|
| `cec.standby <id>` | Sends Standby to the device. |
| `cec.on <id>` | Sends Image View On to the TV (path `0.0.0.0`). For another device, it sends the key `power-on`. The Sky puck ignores CEC keys: use IR. |
| `cec.standbyAll` | Sends one Standby to all devices (a broadcast). |
| `cec.key <id> <key>` | Sends a key press and its release. |
| `cec.raw <hex>` | Sends a frame, such as `"1f:36"`. tally replaces the first digit (the sender) with its own address. |

- An action to a device fails when the device is not on the bus.
- An action waits when the adapter is `offline`. It sends when the adapter is `ready` again. It waits 15 s at most, then it fails.
  The HDMI link drops for about 3 s when the Denon turns on (a hotplug). So an input key does not fail at that time.
- An action holds the device lane while it waits. So the next commands to the device stay in their order.
- If the link drops during a send, the action waits for the link and sends again.
- A key is a name, a digit `0` to `9`, or a code in hex, such as `"0x44"`. The names are `select`, `up`, `down`, `left`, `right`, `menu`, `contents`, `back`, `channel-up`, `channel-down`, `input`, `info`, `power`, `power-toggle`, `power-on`, `power-off`, `volume-up`, `volume-down`, `mute`, `play`, `stop`, `pause`, `play-pause`, `rewind`, `fast-forward`, `next` and `previous`.
- `cec.raw` and `cec.key` are escape hatches. Use them to test a device before the deck depends on it.

An example key:

```json
{
  "label": "Projector",
  "status": {"source": "cec.power", "args": ["projector"]},
  "press": {"action": "cec.on", "args": ["projector"]},
  "longPress": {"action": "cec.standby", "args": ["projector"]},
  "states": {
    "on": {"sub": "On"},
    "standby": {"sub": "Standby", "tone": "dim"},
    "offline": {"sub": "OFFLINE", "tone": "dim"}
  }
}
```

## How it works

1. tally opens the adapter. It claims a recording device address (1, 2 or 9) with the name of `osdName`.
   The three playback addresses are often full.
2. tally becomes a follower: it gets the messages to it and the broadcasts.
   It answers Give Device Power Status with "on". It answers other requests that it does not do with Feature Abort, such as Give Deck Status or Menu Request.
   It never answers a reply or a notice.
   The kernel answers Give Physical Address and Give OSD Name.
3. A scan sends Give Physical Address to each logical address. A device answers with its path. Then tally asks each device for its power and its name.
4. tally keeps a map from logical address to path, power, name and vendor. These messages change the map: Report Physical Address, Report Power Status, Set OSD Name, Device Vendor ID, Active Source, Inactive Source, Set Stream Path, Routing Change and Routing Information.
5. Every `every`, tally sends Give Device Power Status to each device on the bus. It also polls the last address of each device of the section that is not on the bus. So tally sees a change that a device does not tell.
6. A full scan runs again each minute.
7. A refresh of a source (for example, after a key press) polls its device at once.

- tally does not send Request Active Source. A device can answer it with Active Source, and then the TV can change its input.
- All messages go through one lane of the adapter, one at a time. CEC is one shared bus. A command to a device takes the device lane first, then the adapter lane.
- When the adapter goes away, the state is `offline`. tally opens it again with backoff (1 s, doubling to 30 s).
- When the kernel drops received messages, each transmit that waits fails. The next poll asks again.
- The states of the first scan show when the devices answered, or at the next tick. So no device shows `absent` while its answer is on the way.
- A failed message (for example, a bad `cec.raw` frame) fails only its action. The bus stays up.

## Other programs on the adapter

The kernel has one set of logical addresses for each adapter, for all programs.

- tally does not take the adapter from another program. If `cec-client` has addresses on the adapter, the state stays `offline`, and the log tells why. tally tries again with backoff.
- If `cec-client` starts while tally runs, `cec-client` clears tally's address and claims its own. tally then sees that its address is gone: an event of the adapter tells it, or a transmit fails. The state goes to `offline`, and tally tries again with backoff.
- libcec asks for the exclusive follower mode. While `cec-client` runs, the kernel gives the received messages to `cec-client` only.
- At the stop, tally releases its address, but only if the address is still tally's.
- If tally stops with no release (for example, after `kill -9`), the address stays on the adapter. The next start of tally takes it again: it has tally's name.

So do not run `cec-client` while tally runs. Stop tally first.

## Permissions

The adapter is `root:video`, mode `0660`. The tally user must be in the `video` group.

## The packages

- `driver/cec`: the public driver. The kernel structs and ioctls, the messages, and the keys.
- `internal/modules/cec`: the module. `bus_linux.go` is the adapter of the driver.
- `internal/modules/cec/cectest`: a fake bus for tests, with devices that move between logical addresses.
