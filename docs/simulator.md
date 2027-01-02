# The play-room simulator

`tally sim` runs the deck with a simulated play room.
The simulator takes the place of the Denon, the CEC bus and the IR unit.
Use it to work on the AV layout at a desk, with a real Stream Deck +, a Harmony remote or both, and no play-room devices.

The engine, the layout and the deck are the normal ones.
Only the drivers of the `denon`, `cec`, `ir` and `hid` modules change.
The code is in `internal/app/sim`.

## Run it

1. Stop the desk tally. It holds the deck:

   ```sh
   systemctl --user stop tally
   ```

2. Run the simulator from the repository:

   ```sh
   go run . sim --config examples/avdeck/layout.json
   ```

   An installed tally of this version or later also has the command: `tally sim --config FILE`.
   To make each delay four times shorter, add `--speed 4`.

3. Type room commands on stdin. Type `help` for the list.
4. Stop the simulator with Ctrl-C.
5. Start the desk tally again:

   ```sh
   systemctl --user start tally
   ```

If no deck is connected, the simulator waits for one. The room, the commands and the remote work while it waits.

## Run it with the remote

The simulator starts the surfaces of the layout. `examples/avdeck/layout.json` has one, `sofa`. See [`harmony-remote.md`](harmony-remote.md).

1. Connect the remote with a USB cable. The computer needs the address `192.168.2.2` on that network adapter.
2. Start the program on the remote. See [Build, test and run](harmony-remote.md#build-test-and-run).
3. Stop each other program that uses UDP port 5578.
4. Run the simulator. To leave the Stream Deck to the desk tally, add `--no-deck`:

   ```sh
   go run . sim --config examples/avdeck/layout.json --no-deck
   ```

The log shows `sofa: the remote is there`. A remote that sleeps, or that is not connected, is not an error.
The trackpad, the keyboard and the gamepad only write the log. To use them on this computer, add `--virtual-inputs`.
The action `surface.find` works too. See [Find the remote](harmony-remote.md#find-the-remote).

Only the play room is simulated. A layout that uses other modules, such as `headset` or `atem`, reaches the real devices.
When the simulator stops, the hard keys of the remote send their real IR signals.

## Flags

| Flag | Default | What it does |
|---|---|---|
| `--config FILE` | (required) | The layout, for example `examples/avdeck/layout.json`. |
| `--speed N` | `1` | Divide each delay by N. `4` is four times faster. |
| `--deep DURATION` | `330s` | The time from light standby to deep standby of the Sky puck, before `--speed`. The real puck took 331 s in one test. |
| `--no-deck` | off | Do not look for a Stream Deck. |
| `--program FILE` | off | The program for a Harmony remote. A remote that runs another one gets it. See [Updates over the link](harmony-remote.md#updates-over-the-link). |
| `--virtual-inputs` | off | The trackpad, the keyboard and the gamepad of a remote work on this computer. Your user needs write access to `/dev/uinput`. |

The configuration mode keeps its overrides in `$XDG_STATE_HOME/tally-sim/tally/theme.json`.
The key of a simulated remote is in the same directory. So the simulator and the daemon have different keys, and the cable gives a new key at each change.
Thus the overrides of the desk do not change.

## The log

Each line of the room starts with `room:`. The other lines come from tally.

- A command that the room gets: `room: denon <- SIBD`, `room: cec <- standby projector`, `room: ir <- sky power`.
- A change of a device: `room: sky: joins the bus at logical address 4`, `room: projector: on`, `room: denon: input BD`.
- A command that a device ignores: `room: denon: ignores SIBD (it just turned on)`.

The polls of tally (power, path and name queries) do not show in the log.

## Room commands

Type one command on each line. A command changes the room from outside tally, as a person with the real remotes does.

| Command | What it does |
|---|---|
| `status` | Show each device. |
| `denon on`, `denon off` | Turn the Denon on, or to standby. |
| `denon input CODE` | Select an input, for example `BD`, `SAT/CBL` or `AUX1`. |
| `denon volume N` | Set the volume, for example `30` or `30.5`. |
| `denon mute on`, `denon mute off` | Mute the Denon, or not. |
| `denon drop` | Drop the telnet connection of tally, as a restart of the Denon does. |
| `projector on`, `projector off` | Press the power key of the projector. |
| `sky on` | Press the power key of the Sky remote: the puck wakes from any standby. |
| `sky off` | Put the Sky puck in light standby. |
| `sky deep` | Put the Sky puck in deep standby now. It leaves the bus. |
| `bluray` or `googletv` with `on`, `off` or `deep` | The same for these devices. |
| `switch on` | Press the power button of the Switch: it wakes from sleep. This is the only way to wake it. |
| `switch off` | Put the Switch to sleep. It leaves the bus. |
| `hotplug` | Drop the HDMI link of the Pi for the hotplug time. |
| `help` | Show the commands. |

## What it models

At the start, all devices are off: the Denon is in standby on `AUX2` (the PC), the Sky puck is in deep standby, and the Switch sleeps off the bus.

| Device | Model | Delay (at `--speed 1`) |
|---|---|---|
| Denon | Telnet on `127.0.0.1`, for the real Denon driver. Power, input, volume, mute and sound mode, with the input list of the play room. It pushes each change. In standby, it ignores each command but power. | It ignores commands for 3 s after it turns on. |
| HDMI link of the Pi | The CEC adapter goes offline when the Denon turns on. | 3 s |
| Projector | CEC TV at address 0. Image View On: it leaves the bus while it warms up, then it is on. Standby: it reports `cooling`, then `standby`. | Warm-up 38 s (half of what CEC reports: the network control can tell "on" sooner), cool-down 5 s |
| Sky puck | No CEC power-on: it ignores all CEC keys. The IR power code (RC6-6-28 `0x0081A0C`) wakes it from any standby. From deep standby, it joins the bus, then it reports `on`. The IR power code is a toggle: when the puck is on, it goes to light standby. CEC Standby also puts it in light standby. After a time in light standby, it goes to deep standby and leaves the bus. It reports `standby` while it wakes. | Joins after 10 s, on after 15 s, deep standby after `--deep` |
| Blu-ray, Google TV | CEC playback devices. The power-on key turns them on; Standby turns them off. When they are on, they take the CEC keys. | On after 15 s, off after 1 s |
| Switch | The Switch OLED in its dock. It sleeps off the bus, so it gets no CEC message: CEC cannot wake it. Only its power button (`switch on`) wakes it. Then it joins the bus and claims the active source. Standby puts it to sleep, and it leaves the bus. When it is on, it takes the CEC keys. | On after 15 s, asleep after 1 s |
| PC | Always on: it is the Pi. | none |

The room reads each IR frame with the RC6 decoder of `driver/ir`. Frames of one code within 300 ms are one press, as a real receiver sees a held key.

## What it does not model

- The picture and the sound. The simulator has no video and no audio.
- The bus and the network have no errors, lost messages or slow answers.
- The Denon does not follow CEC Standby. tally turns it off over telnet.
- The auto-off of the Sky puck, and Wake-on-LAN.
- The Switch does not wake when the projector turns on (Match TV Power State). The Switch does not sleep when the projector turns off.
- The wake methods of the Switch that are not tested: the dock power cycle, an ESP32 and a wired Pro Controller. See "Nintendo Switch OLED" in docs/av-control.md.
- The Epson picture modes and the projector's own controls.
- The timings are from docs/av-control.md where it gives them. The other timings, and the "standby" state while the Sky puck wakes, are guesses.
