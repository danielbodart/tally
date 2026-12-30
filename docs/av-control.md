# A second deck for the AV system

This document is the design for a second Stream Deck + that controls the AV system in the play room.
tally runs on the Moonlight Pi, a Raspberry Pi beside the projector.
The deck selects the input and shows which device is live and which devices are on.
The deck also controls play, pause and volume.

The deck replaces the Logitech Harmony Hub.
Logitech shut down the Harmony servers, so it is not possible to change the hub now.
The normal remote control of each device stays in use.
The deck is for input changes and a clear view of the current state.

The facts below come from tests on 28 and 29 December 2026.
A fact marked "tested" comes from a test on the real devices.
A fact marked "read" comes from documents or source code.

## Status

This document is a plan. `building-blocks.md` gives the changes to tally that come before this work.

What is built:

- **Denon**: `driver/denon` and the `denon` module. See [`modules/denon.md`](modules/denon.md).
  A read-only smoke test on 29 December 2026 read the power, input, volume, mute, sound mode and the input list of the real Denon.
- **CEC**: `driver/cec` and the `cec` module. See [`modules/cec.md`](modules/cec.md).
  It finds the devices by HDMI path, claims a recording address, polls the power, and follows the active source.
  It gives `cec.standby`, `cec.on`, `cec.standbyAll`, `cec.key` and `cec.raw`.
  A read-only scan on the Pi works (29 December 2026). See "Scan by tally (tested)".
- **IR** (`ir` module, `driver/ir`, `driver/lirc`): the one IR queue, the emitters, the code library of the Sky puck in `examples/avdeck/layout.json`, `ir.send`, `ir.raw`, the `ir` source and `tally ir learn`. See [`modules/ir.md`](modules/ir.md).
  The decoders read the captures of 29 December 2026 as the codes in "IR (tested on dan-desktop)". The tests use these captures.
  The pulses of Sky Power are the same as the pulses of the tested script.
- **Core features**: list dials, pages, the deck brightness, the view over the strip, the `if` action, the `first` status and the text panel. See the README: "List dials", "Pages", "Deck brightness", "The strip", "Conditions", "A status from more sources" and "Dials".
  `examples/avdeck/layout.json` has the input keys, All off, Lights, and four dials: controls, volume, inputs and brightness.
  The keys do not change. The deck has no pages now.
  An input key with CEC shows the real state of its device. It shows LIVE only when the Denon is on, has its input, and the device is on.
  When the device is not on, its CEC state wins: RUNNING while it warms up, or STANDBY. Thus "selected but asleep" shows STANDBY.
  When the device is on and the Denon has another input, the key shows READY. It looks like STANDBY: only the word differs. OFFLINE shows when tally has no CEC adapter.
  These are the words of each source: see "The words of a source" in the README.
  The input keys show a large logo and no label. The state word stays.
  The PC key (icon `steam`) shows LIVE when the Denon is on with AUX2. Else it shows READY: the PC is the Pi, so it is never off. With no connection to the Denon it shows OFFLINE.
  The PlayStation key shows LIVE when the Denon is on with its input. It shows STANDBY with another input or when the Denon is in standby, and OFFLINE with no connection to the Denon.
  The other controls read the state of an input key with the source `key`. So the rule for "live" is in one place: the input key.
  An input key runs its steps in parallel branches: the Denon (power on, then the input), the projector (`cec.on`), and the device (`cec.on`, or the IR power of Sky). A failure in one branch does not stop the others.
  An input key also puts each other source that is on in standby: Sky, Google TV, Blu-ray and the Switch, by CEC Standby.
  It does not touch the projector or the Denon. The PlayStation has no CEC, and the PC never turns off, so they get no standby.
  The layout uses `each` for this: one list of the sources, with `except` for the source of the key.
  The Sky key sends the IR power code only when the puck is not on and not warming, because the code is a toggle. It waits for the CEC adapter first, so it never reads "offline" as "asleep".
  The projector has no key of its own. Its power is not part of the input keys.
- **Strip controls**: see [`modules/strip.md`](modules/strip.md).
  The touch strip shows the controls of the live source: the IR keys of Sky, and the CEC keys of Blu-ray, Google TV and the Switch.
  Each source has a Sound controls: a cycle of the Denon sound modes.
  When no source is live, the strip shows "Nothing live" and the state of the Denon, the projector, Sky and the PC.
  A dial with no block over it shows its small panel: the volume, the inputs or the brightness.
  - Dial 1 (Controls): a turn shows the next or the previous controls. A push shows the first controls.
    The controls block names the controls above and below.
    One step back from the first controls, "Quick access" shows the controls block and the small panels of the other three dials.
    Sky, Blu-ray and Google TV have Navigation: dial 3 steps up and down, dial 4 steps left and right. Dial 2 shows the volume.
    A turn to the right steps up. The rate is 4 steps a second, not measured. Navigation is the first controls of Sky and Google TV.
  - Dial 2 (Volume): in every controls, a turn shows the big volume view for 2 s. A push mutes.
  - Dial 3 (Inputs): a turn shows the big view of the 9 inputs, 4 at a time. A push, or the end of the hold time, selects.
  - Dial 4 (Brightness): a turn shows the big brightness view. A push gives the night level, 10%.
- **Work queue**: an input key shows its tasks on the strip, such as "Denon on", "Input BD", "Projector on", "Sky on" and "Google TV standby".
  Each task is a block 2 units wide. The blocks are a log: what waits, what runs, what ended. They go 2 s after a good end. A failure stays.
  See [`modules/strip.md`](modules/strip.md), "The work queue".
  "Sky on" holds the IR power code (no check) and the wait for CEC "on" (the check).
  The key shows RUNNING until all tasks end. The Sky key waits up to 120 s for the puck to tell "on" by CEC.
  - **Switch on**: CEC cannot wake the Switch OLED from dock sleep (see "Nintendo Switch OLED").
    The task sends `cec.on` only if the Switch is in standby on the bus. Then it waits up to 120 s for CEC "on".
    While it waits, the block shows "Press its power button". When Dan presses it, the Switch joins the bus, and the task is done.
    Else the task fails: "did not turn on in 120 s".
  - Each source key with a check waits for proof that its device is on: Sky and the Switch by a wait, Google TV and Blu-ray by `cec.on`.
    The PlayStation has no CEC and no other check, so it has no "on" task.
  - **A failed press**: the key shows FAILED with the amber border, and the failed task stays amber on the strip.
    Both stay until a new press of a key with more than one step, such as an input key or All off, or until the source becomes live after all. No time ends them.
    A touch of the strip or a push of a dial closes the work queue on the strip.
  - **A second press** of an input key stops the press that runs and starts again. A press of another input key also stops it.
    So the user can move away from a device that does not come on.

  | Step | Check |
  |---|---|
  | `denon.power`, `denon.input` | The Denon tells the new state. |
  | `cec.on` | A power poll each 2 s says "on", 120 s at most. The journal shows "warming". |
  | `cec.standby`, `cec.standbyAll` | A power poll says "standby" or the device is gone, 30 s at most. |
  | `wait` | The source has the state. |
  | `ir.send`, `ir.raw` | No check. |
  | `cec.key`, `cec.raw` | No check. |
  | Denon volume, mute, sound mode, `denon.raw` | No check yet. |

- **Key colours**: a live source shows its logo in its brand colour. Google TV is white. The PC shows the Steam logo: READY in grey, and Steam grey (`#C7D5E0`) when live.
  A live key has a white border and the word LIVE in white, with a small green dot before it (`theme.key.liveDot`). The dot is the same as the live dot in the input view.
  A key that runs has the word RUNNING, an amber dot before it, and an amber ring that goes round.
- **All off**: a hold puts the devices in standby. The key shows ON while the Denon, the projector, Sky, Google TV, the Blu-ray player or the Switch is on. It shows STANDBY when they are all off.
  The PC does not count, because the Pi never turns off. While the hold runs, the key shows RUNNING and the strip shows "ALL OFF · PI STAYS ON".
- **Lights**: a key with the word OFFLINE. It has no action yet.
- `examples/avdeck/testdata` has the deck in these states: idle (Google TV live), Sky live, Blu-ray live, Blu-ray asleep, nothing live, the volume view, the input view, an error on the strip, All off that runs, the Sky puck that wakes, all asleep, Quick access, the Sky navigation, the big volume view over the navigation, and the work queue (`queue-tasks.png`, `queue-overflow.png`).
  `source-keys.png` shows each source key in standby, running, ready, live and failed.
  `switch-waiting.png` shows "Switch on" with its hint, and `switch-failed.png` shows the failed task and the FAILED Switch key.
- **Not tested yet**: the CEC keys to Blu-ray, Google TV and the Switch, and the `MS` sound mode commands. The config marks them with `note`.
- **First trial on the Pi** (29 December 2026). These problems came out, and are now fixed:
  - When the Denon turns on, the HDMI link of the Pi drops for about 3 s (a hotplug). `cec.on projector` failed at once, and the press stopped. Now a CEC action waits for the link, 15 s at most.
  - `SIBD` right after `PWON` did nothing: the Denon ignores commands for a few seconds after it turns on. Now `denon.input` and `denon.power` wait until the Denon tells the new state, and send again each second, 10 s at most.
  - The deck showed Sky LIVE while the puck was asleep, because LIVE came from the Denon input only. Now the state of the device wins.
  - The PlayStation key looked live with another input. The probable cause: its "idle" face was the normal, bright face, and a logo key has no label. Now "idle" is dim.
  - The Denon power and input showed the change of a press before the Denon took it. After a failure, that change stayed until the next reply. Now these states come from the Denon only.

## Terms

- **AVR**: audio-video receiver. The Denon AVR-X2300W is the AVR. This document calls it "the Denon".
- **CEC** (Consumer Electronics Control): a protocol that carries commands and state over the HDMI cables.
- **IR**: infrared. A remote control sends IR codes.
- **RC6**: an IR protocol. The Sky puck uses it.
- **Wake-on-LAN**: a network packet that wakes a device.
- **PJLink** and **ESC/VP.net**: network protocols that control projectors.
- **mDNS** (multicast DNS): devices use it to announce their names and services on the local network.
- **Light standby**: the device is asleep, but it stays on the CEC bus.
- **Deep standby**: the device is asleep, and it is not on the CEC bus.
- **Push event**: a message that the Denon sends without a request.

## The devices

| Device | Connection | Control | State |
|---|---|---|---|
| Denon AVR-X2300W | Ethernet, `playroom-avr.lan` (`10.0.0.164`) | Telnet protocol on TCP 23, HTTP on port 80 | Input, power, volume, mute, sound mode, with push events |
| Epson EH-TW7100 projector | HDMI from the Denon | CEC now. Later Wi-Fi with the ELPAP10. RS-232C is possible. | On or standby over CEC |
| Sky Stream puck | Denon HDMI 1, network `playroom-sky.lan` (`10.0.0.239`) | IR (RC6) for power and keys, CEC Standby | CEC power status, only when awake |
| Sony Blu-ray player | Denon HDMI 3 | CEC | On or standby |
| Nintendo Switch | Denon HDMI 4, network `Playroom-Switch` (`10.0.0.178`) | CEC when awake | On or standby, only when awake |
| Google TV ("Play Room TV") | Denon HDMI 5. On the network, probably `Chromecast` (`10.0.0.125`) | CEC | On or standby |
| Moonlight Pi (Raspberry Pi 4) | Denon HDMI 6, Ethernet, `moonlight` (`10.0.0.142`) | Runs tally | Itself |
| PlayStation (visits only) | Denon input `DVD` | Not tested | Not connected now |
| Harmony Hub | Network, `10.0.0.244` | Local API, IR for the codes it has | Not used |

The gateway gives the Denon and the Sky puck fixed addresses and names (`nix-config/hosts/gateway/gateway.sh`).

### Input map (tested)

The Denon gives the input names with `SSFUN ?`.
The names below are the names that Dan gave to the inputs in the Denon.

| Denon code | Name in the Denon | HDMI path | CEC |
|---|---|---|---|
| `SAT/CBL` | Sky | `1.1.0.0` | Yes, only when awake |
| `BD` | Blu-ray | `1.3.0.0` | Yes |
| `GAME` | Switch | `1.4.0.0` | Yes, only when awake |
| `MPLAY` | Google TV | `1.5.0.0` | Yes |
| `AUX2` | PC (the Moonlight Pi) | `1.6.0.0` | The Pi itself |
| `DVD` | Playstation | not known | Not connected now |
| `TV` | TV Audio | `0.0.0.0` | The projector |

`SSFUN ?` also gives two inputs that are not in the table: `AUX1` with the name "AUX1", and `CD` with the name "CD".
The AV deck reads its input list from the Denon (`denon.inputs`), not from the config.

The HDMI path is the CEC physical address.
`1.x.0.0` means projector input 1, then Denon input x.

`SSSOD ?` gives `USE` or `DEL` for each source:

- In use: `DVD`, `BD`, `TV`, `SAT/CBL`, `MPLAY`, `BT`, `GAME`, `AUX1`, `AUX2`, `TUNER`, `IRADIO`, `SERVER`.
- Deleted: `CD`, `USB/IPOD`, `FAVORITES`, `SIRIUSXM`.

## Denon AVR-X2300W

### Telnet protocol (tested)

The telnet protocol sends lines of plain text over TCP.

- Connect to TCP port 23. No init message is necessary.
- End each command with `\r`. Each reply line ends with `\r` only.
- One query can give several lines. For example, `SI?` gives `SIAUX2` and `SVOFF`.
- **The Denon accepts one client only.** The Denon refuses a second connection while the first is open.
- The Denon sometimes refuses a fast reconnect after a close.
  So a client must reconnect with backoff (a longer wait after each failure).
- When its state changes, the Denon sends the same lines as push events. For example, `SIGAME` or `MV50`.
  Tested on 30 December 2026: the Denon pushes status lines with no query.
- The Denon menu has Network Control set to "Always On". ECO mode does not matter.
- In standby, the Denon keeps its last input. The HTTP status gave `Power OFF` with input `SAT/CBL`.
- The Sky puck woke and claimed the active source, but the Denon stayed in standby.
  So tally must send `PWON` itself.

- The lists of `SSFUN ?` and `SSSOD ?` have no end line. The replies of two queries can mix:
  the `PS` lines of `MS?` came between the `SSFUN` lines. Tested on 29 December 2026.
- In standby, `MVMAX` was `71`, not `98`. Tested on 29 December 2026.

Queries and their replies (tested):

```
PW?        -> PWON
ZM?        -> ZMON
SI?        -> SIAUX2, SVOFF
MV?        -> MV255, MVMAX 98      (25.5 on a 0-98 scale; dB = value - 80 = -54.5)
MU?        -> MUOFF
MS?        -> MSSTEREO, PSDRC AUTO, PSLFE 00, PSBAS 50, PSTRE 50, PSTONE CTRL OFF
SSFUN ?    -> SSFUNSAT/CBL Sky, SSFUNMPLAY Google TV, SSFUNGAME Switch, ...
SSSOD ?    -> SSSOD<source> USE or DEL, one line for each source
SSINFFRM ? -> SSINFFRMAVR 3700-4058-3040, SSINFFRMDTS 3.90.50.00
```

Other query results (tested):

- `SI` gives `SAT/CBL`.
- `MS` gives `DOLBY SURROUND`.
- `PSDYNVOL` gives `MED`.
- `PSMULTEQ` gives `AUDYSSEY`.
- `PSBAS` and `PSTRE` give `50`.
- `PSLFE` gives `00`.
- `PSDRC` gives `AUTO`.

Commands (read in the denonavr source, not tested):

| Action | Command |
|---|---|
| Power | `PWON`, `PWSTANDBY` |
| Input | `SI<code>`, for example `SISAT/CBL`, `SIGAME` |
| Volume | `MVUP`, `MVDOWN`, or `MV<NN>` and `MV<NNN>` for half steps |
| Mute | `MUON`, `MUOFF` |
| Sound mode | `MSSTEREO`, `MSDIRECT`, `MSMOVIE`, `MSMUSIC`, `MSGAME`, `MSAUTO` |
| Quick select | `MSQUICK1` to `MSQUICK4` |

### Telnet findings (tested on 30 December 2026)

Dan's AVR-X2300W has firmware `AVR 3700-4058-3040` and `DTS 3.90.50.00`.

The three input queries:

| Query | What it gives | Reply |
|---|---|---|
| `SSFUN ?` | The name of each input that the user can rename. The Denon pads the names with spaces. | `SSFUNDVD Playstation`, `SSFUNBD Blu-ray`, `SSFUNTV TV Audio`, `SSFUNSAT/CBL Sky`, `SSFUNMPLAY Google TV`, `SSFUNGAME Switch`, `SSFUNAUX1 AUX1`, `SSFUNCD CD`, `SSFUNAUX2 PC` |
| `SSSOD ?` | `USE` or `DEL` for each input. Only the inputs with `USE` show on the Denon. | `SSSODDVD USE`, `SSSODBD USE`, `SSSODTV USE`, `SSSODSAT/CBL USE`, `SSSODMPLAY USE`, `SSSODBT USE`, `SSSODGAME USE`, `SSSODAUX1 USE`, `SSSODCD DEL`, `SSSODAUX2 USE`, `SSSODTUNER USE`, `SSSODUSB/IPOD DEL`, `SSSODFAVORITES DEL`, `SSSODIRADIO USE`, `SSSODSIRIUSXM DEL`, `SSSODSERVER USE` |
| `SSHDM ?` | The HDMI input of each input. tally does not use it. | `SSHDMDVD HD2`, `SSHDMBD HD3`, `SSHDMTV OFF`, `SSHDMSAT/CBL HD1`, `SSHDMMPLAY HD5`, `SSHDMGAME HD4`, `SSHDMAUX1 FRO`, `SSHDMCD OFF`, `SSHDMAUX2 HD6` |

`BT`, `TUNER`, `IRADIO` and `SERVER` are in use and have no `SSFUN` name.
The driver gives them fixed names: "Bluetooth", "Tuner", "Internet Radio" and "Media Server".

Zones:

- Zone 2 was on (`Z2ON`, `Z2TUNER`, `Z240`) while the main zone was on.
- `ZMOFF` turns off only the main zone. Zone 2 stays on.
- `PWSTANDBY` turns off all zones. The reply is `ZMOFF`, `PWSTANDBY`, `Z2OFF`.
- `denon.power standby` sends `PWSTANDBY`. "All off" on the AV deck uses it.

Other facts:

- The Denon accepts one telnet connection at a time. A second connection gets "connection refused".
- The Denon pushes status lines with no query.
- `HD?`, `DC?`, `VSSC ?`, `VSVST ?`, `Z3?` and `SSTPN ?` get no reply on this model.

### Command rate (read)

- The denonavr library waits up to 2 s for the reply with the same prefix.
- Send no more than one command each 100 ms.
- If nothing arrives for 30 s, send `PW?`.
- If nothing arrives for 60 s, reconnect.

### Power follow (tested)

- The Denon follows the projector off. About 15 s after the projector goes to standby, the Denon turns off too.
- The probable cause is the HDMI "Power Off Control" setting of the Denon. The cause is not confirmed.
- Dan plans to turn off the "follow other devices" settings on each device when tally controls the room.

### HTTP (tested, read-only)

- `GET /goform/formMainZone_MainZoneXmlStatusLite.xml` gives power, input, volume and mute.
- `POST /goform/AppCommand.xml` works on port 80. Port 8080 does not work on this model.
- `GET /goform/formiPhoneAppDirect.xml?<command>` sends a telnet command over HTTP. This fact is read, not tested.
- HTTP has no push events. Use HTTP only as a fallback.

### Firmware

The Denon has firmware `3700-4058-3040`.
Owners on AVForums report that this is the newest version for the AVR-X2300W.
Denon gives no downloads or release notes, so this fact is not confirmed.

## CEC

### On the Pi (tested)

- The Pi 4 has the kernel CEC driver: `/dev/cec0` (HDMI 0) and `/dev/cec1`. The group is `video`.
- moonlight-qt does not use CEC. It does not use libcec, and it does not open a CEC device.
- `cec-client` (libcec 7.0.0) is installed. `cec-ctl` is not installed. apt has no `v4l-utils` on this image.
- `cec-client -s` does not wake devices and does not make the Pi the active source. Use it for scans.

To send several messages:

1. Run `cec-client -d 8 -t r` without `-s`.
2. Wait about 3 s for `cec-client` to register.
3. Send the `tx` lines.
4. Send `q` at the end. Without `q`, `cec-client` does not exit.

`-d 8` logs the traffic. `<<` is a message that the Pi sends. `>>` is a message that the Pi receives.

### What CEC gives (tested)

- **Power state** of each device: on or standby.
- **Active source**: the device that is live. The Switch and the Sky puck claimed the active source when they were live.
  The Pi does not claim it, so `AUX2` shows no active source.
- **Names**: each device gives a name, for example `Sky`, `NintendoSwitch`, `BD`.
- **Devices in deep standby leave the bus.** The Sky puck and the Switch do this.
  So for these devices, "not on the bus" means "off".
- **The projector leaves the CEC bus during its warm-up.** So for the projector, "not on the bus" does not mean "off".
  tally shows RUNNING for the projector, not an off state.
- The Sky puck reported "standby" when it was awake but not live. When it was live, it reported "on".
- When all devices are off, the projector, the Denon, the Blu-ray player and the Google TV still answer with "standby".
- The Switch needs the **Match TV Power State** setting on to use CEC. This setting is on.
  After the Switch woke, it was on the bus only at the second scan.

### Scan by tally (tested)

On 29 December 2026, a test program of `driver/cec` scanned the bus from the Pi.
It sent only Give Physical Address, Give Device Power Status and Give OSD Name.
The Sky puck and the Switch were in deep standby.

- `/dev/cec0` (`vc4-hdmi-0`) has the HDMI link, at `1.6.0.0`. `/dev/cec1` has no link (`f.f.f.f`).
- The adapter can have one logical address. tally claimed recording 1 with the name `tally`.
- The scan of 14 addresses and the polls of 4 devices took about 2.7 s.

| Logical address | Path | Type | Power | Name |
|---|---|---|---|---|
| 0 | `0.0.0.0` | TV | standby | none (no answer to Give OSD Name) |
| 5 | `1.0.0.0` | audio | standby | `AVR-X2300W` |
| 8 | `1.3.0.0` | playback | standby | `BD` |
| C | `1.5.0.0` | playback | standby | `Play Room TV` |

- **The Google TV uses logical address C (backup 1)**, not a playback address. So a scan must ask all addresses 0 to 14.
- The projector does not give a name.

### Rules for the client

1. **Use a recording device address (1, 2 or 9).** CEC has only three playback addresses (4, 8 and B).
   When the Sky puck, the Blu-ray player and the Switch were awake, they used all three addresses.
   The Pi could not join as a playback device.
2. **Find each device by its HDMI path or its name, not by its logical address.** The logical addresses change when devices wake.
3. Do not claim the active source, except when the user asks for it.
4. Do not wake devices, except when the user asks for it.
5. Use the kernel CEC API from Go with `syscall` ioctls: `CEC_ADAP_S_LOG_ADDRS`, `CEC_S_MODE`, `CEC_TRANSMIT`, `CEC_RECEIVE`, `CEC_DQEVENT`.
   This API needs no cgo and no third-party module.
6. Listen for `Active Source`, `Report Power Status` and `Routing Change`.
7. Poll the power state of each known path at an interval. Some devices do not announce a change.
8. Answer `Give OSD Name`. The Sky puck asks the Pi for its name.

### Remote keys (tested on the Sky puck only)

CEC `User Control Pressed` sends a remote key to one device.
The Epson guide lists play, pause, stop, skip and volume as "Connected Devices Operations".
So the bus carries these keys.

- The Sky puck **ignores** the keys. Pause (`0x46`) and Play (`0x44`) did nothing during a program.
  The Sky puck sent no `Feature Abort`. So CEC gives no sign that a key failed.
- Test the Google TV, the Blu-ray player and the Switch before the deck depends on CEC keys for them.

## Epson EH-TW7100

- CEC works now. The projector reports on or standby. Its vendor and CEC version are "unknown".
- CEC Standby (`10:36`, sent from logical address 1) puts the projector in standby. Tested.
- For the CEC bus during warm-up, see "What CEC gives". For the Denon after the projector turns off, see "Power follow".
- The EH-TW7100 guide names the **ELPAP10** wireless LAN unit (802.11b/g/n, 2.4 GHz only, channels 1, 6 and 11).
  The ELPAP10 joins a home network in "Advanced" connection mode. Dan plans to buy one (about £25).
- With **Extended → Standby Mode → Communication On**, the projector "can be monitored over a network" in standby.
- The guide does not mention PJLink, ESC/VP.net or web control.
  Epson business projectors use PJLink on TCP 4352 and ESC/VP.net on TCP 3629. "Next tests" gives the test.
- The home access points use WPA2-PSK with AES (`psk2+ccmp`), optional management frame protection, and 802.11r (fast roaming).
  A device from 2015 supports these settings.
- If 802.11r stops the ELPAP10 connection, add a second 2.4 GHz SSID without 802.11r. Do not make the main network less secure.
- The projector has an RS-232C serial port. The cable run to the ceiling is about 5 m.
  RS-232 at 9600 baud works well over that length.
- If RS-232C becomes necessary, use thin Cat5 and RJ45-to-DB9 adapters. Epson usually needs a crossed (null modem) cable.

## Projector screen

- The screen moves with the projector power. Tested:
  - The 12 V trigger output of the projector drives the RF (radio) remote of the screen.
  - The RF remote moves the screen.
- The screen accepts IR, RF and a 12 V trigger.
- Dan wants to remove the RF remote. Its battery goes flat, and it sits on the projector.

Options for the replacement:

| Option | Parts | Software | Note |
|---|---|---|---|
| A. A direct 12 V wire from the projector trigger to the 12 V input of the screen | One cable | None | No battery. Needs a cable run to the screen motor. |
| B. tally sends the IR codes of the screen through the second emitter port of the MCE unit | One emitter | IR codes in the library | The MCE unit learns the codes from the IR remote of the screen. tally can then move the screen without the projector. |

## Sky Stream puck

### Network (tested)

- The MAC address is `04:b8:6a:1c:2b:c3`. The vendor prefix `04:b8:6a` is SKY UK LIMITED.
  The house has two more Sky devices with that prefix, in other rooms.
- When awake, the Sky puck announces `_rdk-rics._tcp` on port 8091 over mDNS, with the name "Cinema room [1C:2B:C3]".
  The record has `wol_mac=04:b8:6a:1c:2b:c3`, `wol_ip`, `wol_ri=500` and `wol_to=10000`.
  The probable meaning is: send a Wake-on-LAN packet each 500 ms, for up to 10 s.
- Sky gives no local API for Stream. The Home Assistant Sky integration supports only Sky+ HD and Sky Q.
- A reverse-engineered protocol exists (`jatatech/sky_stream_remote`): a WebSocket on port 8091 with mutual TLS.
  It uses a client certificate and key from the Sky remote app.
- **Do not use this protocol.** With it, tally shows Sky's credentials as if tally were the Sky app.
  Also, the certificate expires on 30 April 2027.

### Power states (tested)

The Sky puck has three states. Each method works only in some states.

| State | Ping | CEC | Picture |
|---|---|---|---|
| On | answers | "on", and the active source when live | yes |
| Light standby | answers | "standby" | no |
| Deep standby | silent | not on the bus | no |

| Method | Result |
|---|---|
| Wake-on-LAN, broadcast to `10.0.0.255:9` | Deep standby → light standby, in about 6 s. **It does not turn on the picture.** |
| Wake-on-LAN in light standby, broadcast or to `10.0.0.239` ports 9 and 7 | No change |
| CEC Standby (`14:36`) to the Sky puck | On → light standby. Works. |
| CEC "Power On Function" (`0x6D`) and "Power" (`0x40`) keys | No change |
| CEC Set Stream Path to `1.1.0.0` (`1F:86:11:00`) | No change |
| **IR Power `0x0081A0C`, 5 frames** | **Light or deep standby → on.** The Sky puck answers ping in about 10 s, and CEC reports "on". |

- After a CEC Standby, the Sky puck goes to deep standby in about 5.5 minutes (331 s in one test).
- The Sky puck answers ping in light standby. So ping is not an "off" signal. Use the CEC power status for the key state.
- **IR Power is the only method that turns on the Sky puck.** Wake-on-LAN is not necessary.
- Auto-off (tested): with no input, the Sky puck went from on to light standby at 09:09:34.
  It went to deep standby 4 min 15 s later, at 09:13:48.
- After the Sky puck went to sleep, the Denon stayed on for the full 40 minute observation.
  So tally needs a rule for this. See "Rules" in the Design section.
- When the Sky puck turns on, it also turns on the projector and the Denon.
  The "power on with other devices" settings cause this. Dan plans to turn off these settings when tally controls the room.

### IR (tested on dan-desktop)

The MCE unit captured the codes below from the Sky Stream remote of the play room, on 29 December 2026.
Two presses, or the HACF forum table, confirm each code.

- **Protocol: RC6 mode 6, 28 bits, 36 kHz.** One time unit is 444 µs.
- The leader is about 2750 µs mark and 800 µs space. A mark is a time with IR on. A space is a time with IR off.
- A code is 7 hex digits: `0x00`, a 12-bit group, and an 8-bit command.
- Most keys use group `0x816`. Power and Home use group `0x81A`.
- The RC6 toggle bit stays at 0. Two Power presses gave the same code. So tally can send the same code each time.
- **Sky Q codes do not work on the Sky puck** (hifi-remote forum).
- The Linux kernel encodes RC6 mode 6 with 20, 24 and 32 bits only. So tally must make the 28-bit pulses itself.
- To put the remote in IR mode, hold 4 and 6 together for a few seconds.

| Key | Code | Key | Code |
|---|---|---|---|
| Power | `0x0081A0C` | Back | `0x0081683` |
| Colours | `0x008162F` | Home | `0x0081ACC` |
| "…" | `0x008162C` | "+" | `0x0081630` |
| Play/Pause | `0x008163E` | Mic | `0x008162B` |
| Up | `0x0081658` | Digits 1 to 9 | `0x0081601` to `0x0081609` |
| Left | `0x008165A` | Digit 0 | `0x0081600` |
| OK (centre of the ring) | `0x008165C` | | |
| Right | `0x008165B` | | |
| Down | `0x0081659` | | |

- The remote has no Stop, Rewind, Fast Forward or Channel keys.
- **Mute and Volume send Sony TV codes**, not Sky codes.
  The codes use Sony SIRC (the Sony IR protocol), 12 bits, device 1.
  The commands are `0x14` (Mute), `0x12` (Vol up) and `0x13` (Vol down).
- A longer press of Power gives `0x0081631` first.
  If you hold Power, the remote then sends the Sony TV power code (command `0x15`) again and again.
- Both remotes in the house do this, so both remotes are set for a Sony TV.
  tally controls the Denon over telnet. Only the Harmony remote sends these codes, when tally does not answer (`sony-tv` in the `ir` section).

### IR sender (tested)

The MCE USB IR transceiver ("Philips eHome Infrared Transceiver") is the sender.
This document calls it "the MCE unit".

- The Linux driver `mceusb` loads automatically. It gives `/dev/lirc0`, with send and receive.
- On dan-desktop, the node is `root:root`, mode `0600`, so a test there needs sudo.
- The MCE unit sends through IR emitter leads on two 3.5 mm jacks. The MCE unit itself has no emitter.
- A Harmony Hub emitter on a 2.5 mm to 3.5 mm adapter works.
  The driver does not detect this emitter, so it reports "0x0 cabled". But the emitter still sends.
- In a loopback test, the MCE unit receives its own signal:
  - `ir-ctl -c 36000 -e 1,2 --send=<capture>` sent Play/Pause.
  - The receiver of the MCE unit decoded `0x008163E`.
  - With the emitter disconnected, nothing arrived.
- Put the emitter on the IR sensor of the Sky puck, or a few centimetres from it.
- On the Pi, `/dev/lirc0` is `root:video`, mode `0660`. So a user in the `video` group can send.
  A loopback test with the receiver on top of the Sky puck decoded the sent code correctly.
- Send each press as several frames, as the remote does. Send 3 frames for a key and 5 for Power, about 100 ms apart.
  Play/Pause works this way (tested).
- tally writes pulses to `/dev/lirc0` with file writes and one ioctl for the carrier. This needs no new dependency.
- The MCE unit is also an input device. moonlight-qt opens all input devices, so it can see the received keys.

## Nintendo Switch OLED

The console is a Switch 1 (OLED model). When it sleeps in the dock, it leaves the CEC bus. tally cannot wake it yet.
The Switch key tells Dan to press the power button, and waits 120 s for the Switch to come on. See "What is built".

### Wake methods (research, not tested)

These results come from what the sources report. Nobody tested them in the play room.

| Method | Result |
|---|---|
| CEC | No source shows a CEC message that wakes it. "Match TV Power State" works one way: a Switch that wakes turns the TV on, and TV off puts the Switch to sleep. |
| Bluetooth from the Pi | Does not work. The wake is a special radio exchange that BlueZ cannot send ([joycontrol issue 8](https://github.com/Poohl/joycontrol/issues/8)). |
| Wired USB pad in the dock | Does not work. HOME on a wired pad does not wake it ([HORI](https://hori.jp/support/nsw/homebutton)). |
| Wake-on-LAN, IR, Nintendo apps | No source shows a wake. |
| Dock power cycle | Can work. [SwitchWaker](https://github.com/BRUNOsys-UG/SwitchWaker) says that the console wakes for a short time when the dock power comes back. Needs a smart plug. |
| ESP32 as a Pro Controller | Can work. [NS1-Wakeup-Demo](https://github.com/khatharr/NS1-Wakeup-Demo) wakes a Switch 1. It needs a classic ESP32, chip revision 3, on USB serial. Not confirmed by others. Licence CC BY-NC. |
| Real Pro Controller, HOME wired to a Pi GPIO | Most dependable. A paired controller that sends HOME is the normal wake. Needs a transistor or an optocoupler and soldering. |

Order to try:

1. Unplug the dock power for some seconds. Plug it in again. Watch CEC: the Switch must claim the active source.
2. If that fails, try the ESP32.
3. If that fails, wire a Pro Controller to a GPIO pin.

## Lights and blinds (later)

- Dan has IKEA lights on a **TRÅDFRI gateway**.
- The gateway has a local protocol: CoAP (Constrained Application Protocol) over DTLS (TLS for UDP), on UDP port 5684.
- You make a key one time with the code on the gateway. After that, the protocol uses no cloud.
- Go's standard library has no DTLS. `pion/dtls` is the only good Go library, and it breaks tally's dependency rule.
  So use a command key first: a key that runs a tool such as `coap-client` from libcoap.
- IKEA replaced TRÅDFRI with DIRIGERA. DIRIGERA has an HTTPS API. Go supports HTTPS with the standard library.
- Electronic blinds can come later. The blind model is not chosen.

## Design

### Where tally runs

- tally runs on the Pi, as a system service.
- The Pi runs Raspberry Pi OS (Debian 13, aarch64).
  nix-raspios-imagebuilder builds the image from `nix-config/hosts/moonlight`.
- The home-manager module does not apply.
  The image installs the binary, a systemd unit and a udev rule through its `files` option.
- The tally user needs:
  - the `video` group for `/dev/cec0`
  - access to the hidraw device of the deck
  - access to `/dev/lirc0`.
- The arm64 release binary is 8.5 MB, stripped.

### The deck

- The deck is a second Stream Deck +, with a USB cable to the Pi.
- A passive USB 2.0 cable works up to 5 m. An active cable works up to about 10 to 15 m.

### Signals

| Signal | Source | Used for |
|---|---|---|
| Live input | Denon `SI` | Which input key is bright |
| Device power | CEC power state, or "not on the bus" | Normal or dim |
| Volume and mute | Denon `MV`, `MU` | The volume dial and its panel |
| Sound mode | Denon `MS` | A dial or a mode |
| Projector power | CEC now, later PJLink or ESC/VP.net | Warm-up and cool-down |
| Active source | CEC | Where play and pause go |

The Denon input is the main signal for "live".
The CEC active source is not reliable on this bus, because the Pi does not claim it.

### Key states

| State | Signal | Look |
|---|---|---|
| Live | The Denon is on, its input is this device, and CEC says on (a device with no CEC: the Denon only) | Bright, full colour |
| Ready | CEC says on, and the device is not live | Dim, with the word READY |
| Running | A press started the device, and CEC does not say on yet. Or the projector is in its warm-up | RUNNING |
| Standby | CEC says standby, or the device is not on the bus. This state wins over the Denon input | Dim, with the word STANDBY |
| Offline | tally has no CEC adapter. For the PC and the PlayStation: no connection to the Denon | Dim, with the word OFFLINE |

### Layout (decided by Dan)

| | 1 | 2 | 3 | 4 |
|---|---|---|---|---|
| **Top row** | Sky | Google TV | Blu-ray | All off |
| **Bottom row** | Switch | PC (Moonlight) | PlayStation | Lights |

All off is at the end of the top row, away from the input keys.

- **An input key does all the steps.** For Sky, three branches run at the same time:
  1. Turn on the Denon (`PWON`), then select the input (`SISAT/CBL`).
  2. Turn on the projector over CEC. The 12 V trigger of the projector lowers the screen.
  3. Wake the device. For Sky, send the IR power code.

  The key shows RUNNING until CEC says on. A press of an input key does not change the page.
- **Controls:** the touch strip shows the controls of the live source. See "What is built".
- **All off:**
  1. Send a CEC Standby to each device, or send one broadcast.
  2. Send `PWSTANDBY` to the Denon.
  3. Put All off on `longPress`, so that a tap does nothing.
- **Icons:** the input keys show a logo and no label: `sky`, `google`, `disc`, `nintendo-switch` and `playstation`.
  A key with no label has a larger icon. Its `id` names it on the strip.
  The other keys show a tally icon and a label.
  The logos come from open icon sets. THIRD_PARTY_NOTICES.md gives the sources and the licences.
  The file of a logo sets its optical balance with its viewBox. A wide, flat logo has little ink.
  So its file has a tighter viewBox, and the logo shows larger: Sky and PlayStation by 1.2, DVD by 1.3.
  A different logo can come from a file: `"icon": "file:///home/dan/.config/tally/logos/sky.svg"`.
  An SVG file in one colour takes the colour of the tone. See "Icons from a file" in the README.
  Dan selected the icons from the mockups and from candidates of seven icon sets.
- **Dials:** controls, volume, inputs and brightness. See "Strip controls" in "What is built".
- **Manual input override:** a dial lists the inputs in use (`SSSOD ?`) with Dan's names (`SSFUN ?`).
- **Advanced settings:** a mode that gives the dials other functions.
  The Denon settings in "Other query results" suit this page.
  Pages give this now: see "Pages" in the README.
- **Sleep:** the deck sleeps when the projector is off. The Pi has no GNOME.

### Rules

- When the device of the live input goes to standby, tally puts the Denon and the projector in standby too.
  The reason: the Sky puck sleeps after a time with no input, and the Denon does not follow it.

### IR model

- The room has one IR queue. The IR codes of every device go through it.
- The emitters of the MCE unit (two ports) are outputs of this queue. No device owns an emitter.
- By default, every emitter and all its ports reach a device. A device can name its emitters and ports.
- Codes are data in a library. Each code has the name `<device>.<key>`.
- tally can learn new codes with the receiver of the MCE unit.
- Each device also has its own queue, so two commands to one device never overlap.
  The IR queue is a second, shared level below the device queues.

### Best channel for each action

- tally is not limited to one channel for a device. Each action of each device uses the channel that works best.
  The channels are CEC, IR, the Denon telnet and, later, the network APIs of the devices.
- Use CEC when it is fast and reliable for that action. Use IR when CEC is slow or fails.
- IR has one risk: a signal can miss the device when the emitter is not in the correct position.
  CEC and the network report a failure. IR does not.
- One key can use more than one channel. For example, it can send by IR and then check the result by CEC.
- Test each action on each channel, and record the result in this document.
- Learn the IR codes of the other devices too (Blu-ray, Google TV, Switch, projector, screen), so that IR is always a choice.

### Navigation steps

- Each device has a maximum step rate for navigation keys, such as Up, Down, Left and Right. Measure it.
- tally sends steps no faster than that rate.
- Steps that come in faster wait in a short queue.
- When the dial or the key stops, tally drops every step that still waits.
  So the menu stops at once, and does not move on after the hand stops.

## Plan

1. Build the building blocks from `building-blocks.md` that this deck needs.
   These are the source and action contracts, and a platform with no desktop.
2. Done: the `denon` driver: one telnet connection, push events, reconnect with backoff, and a fake for tests.
3. Done: the `cec` driver and module: kernel ioctls, a recording device address, devices by HDMI path, and a fake bus for tests.
4. Done: the `ir` driver: RC6 pulses to `/dev/lirc0`, with the carrier ioctl. Also NEC, SIRC, raw, Pronto and the learn command.
5. Add the Pi to the moonlight image: the binary, the system unit, the udev rule and the groups.
6. Mock up the keys. Make the layout. Test it with Dan.
7. When the ELPAP10 arrives, test PJLink and ESC/VP.net. If one works, add a projector source.

## Next tests

1. Test CEC play and pause on the Google TV and the Blu-ray player.
2. Test PJLink and ESC/VP.net on the projector when the ELPAP10 arrives.
3. Learn the IR codes of the screen with the receiver of the MCE unit. Send them through the second emitter port.
4. Turn off "Power Off Control" on the Denon. Make sure that the Denon does not follow the projector off now.
5. Measure the maximum navigation step rate of each device, on each channel (IR and CEC).
6. Compare CEC and IR for each key of each device: the delay, and how often a step is lost.
7. Test the dock power cycle on the Switch: does it wake and claim the active source?
