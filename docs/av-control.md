# A second deck for the AV system

This document is the design for a second Stream Deck + that controls the AV system in the play room.
tally runs on the Moonlight Raspberry Pi beside the projector.
The deck selects the input, shows what is live and what is on, and controls play, pause and volume.

It replaces the Logitech Harmony Hub. Logitech shut down the Harmony servers, so the hub can no longer change.
The normal remotes of each device stay in use. The deck is for input changes and a clear view of the current state.

The facts below come from tests on 28 December 2026, unless a line says otherwise.
"Tested" means that we saw it on the real devices. "Read" means that it comes from documents or source code.

## Status

This is a plan. No code exists yet.
`building-blocks.md` gives the changes to tally that come before this work.

## The devices

| Device | Connection | Control | State |
|---|---|---|---|
| Denon AVR-X2300W | Ethernet, `playroom-avr.lan` (`10.0.0.164`) | Telnet protocol on TCP 23, HTTP on port 80 | Input, power, volume, mute, sound mode, with push events |
| Epson EH-TW7100 projector | HDMI from the AVR | CEC now. Later Wi-Fi with the ELPAP10 unit. RS-232C is possible. | On or standby over CEC |
| Sky Stream puck | AVR HDMI 1, network `playroom-sky.lan` (`10.0.0.239`) | Wake-on-LAN, CEC Standby, IR for keys | CEC power status, only when awake |
| Sony Blu-ray player | AVR HDMI 3 | CEC | On or standby |
| Nintendo Switch | AVR HDMI 4, network `Playroom-Switch` (`10.0.0.178`) | CEC when awake | On or standby, only when awake |
| Google TV ("Play Room TV") | AVR HDMI 5, probably `Chromecast` (`10.0.0.125`) on the network | CEC | On or standby |
| Moonlight Pi (Raspberry Pi 4) | AVR HDMI 6, Ethernet, `moonlight` (`10.0.0.142`) | Runs tally | Itself |
| PlayStation (visits only) | AVR input `DVD` | Not tested | Not connected now |
| Harmony Hub | Network, `10.0.0.244` | Local API, IR for the codes it has | Not used |

The gateway gives the Denon and the Sky puck fixed addresses and names (`nix-config/hosts/gateway/gateway.sh`).

### Input map (tested)

The AVR gives the input names with `SSFUN ?`. The names below are Dan's names in the AVR.

| Denon code | Name in the AVR | HDMI path | CEC |
|---|---|---|---|
| `SAT/CBL` | Sky | `1.1.0.0` | Yes, only when awake |
| `BD` | Blu-ray | `1.3.0.0` | Yes |
| `GAME` | Switch | `1.4.0.0` | Yes, only when awake |
| `MPLAY` | Google TV | `1.5.0.0` | Yes |
| `AUX2` | PC (the Moonlight Pi) | `1.6.0.0` | The Pi itself |
| `DVD` | Playstation | not known | Not connected now |
| `TV` | TV Audio | `0.0.0.0` | The projector |

The HDMI path is the CEC physical address. `1.x.0.0` means projector input 1, then AVR input x.

## Denon AVR-X2300W

### Telnet protocol (tested)

- Connect to TCP port 23. No init message is necessary.
- End each command with `\r`. Each reply line ends with `\r` only.
- One query can give several lines. For example, `SI?` gives `SIAUX2` and `SVOFF`.
- **The AVR accepts one client only.** A second connection is refused while the first is open.
  A client must reconnect with backoff, because a fast reconnect after a close is sometimes refused.
- The AVR sends the same lines without a request when its state changes. For example, `SIGAME` or `MV50`.
  This was read in the denonavr source. It was not tested, because a test needs a real state change.
- Network Control is set to "Always On" in the AVR menu. ECO mode does not matter.
- In standby, the AVR keeps its last input. The HTTP status gave `Power OFF` with input `SAT/CBL`.
- When the Sky puck woke and claimed the active source, the AVR stayed in standby. So tally must send `PWON` itself.

Queries and their replies (tested):

```
PW?        -> PWON
ZM?        -> ZMON
SI?        -> SIAUX2, SVOFF
MV?        -> MV255, MVMAX 98      (25.5 on a 0-98 scale; dB = value - 80 = -54.5)
MU?        -> MUOFF
MS?        -> MSSTEREO, PSDRC AUTO, PSLFE 00, PSBAS 50, PSTRE 50, PSTONE CTRL OFF
SSFUN ?    -> SSFUNSAT/CBL Sky, SSFUNMPLAY Google TV, SSFUNGAME Switch, ...
SSINFFRM ? -> SSINFFRMAVR 3700-4058-3040, SSINFFRMDTS 3.90.50.00
```

Commands (read in the denonavr source, not tested):

| Action | Command |
|---|---|
| Power | `PWON`, `PWSTANDBY` |
| Input | `SI<code>`, for example `SISAT/CBL`, `SIGAME` |
| Volume | `MVUP`, `MVDOWN`, or `MV<NN>` and `MV<NNN>` for half steps |
| Mute | `MUON`, `MUOFF` |
| Sound mode | `MSSTEREO`, `MSDIRECT`, `MSMOVIE`, `MSMUSIC`, `MSGAME`, `MSAUTO` |
| Quick select | `MSQUICK1` to `MSQUICK4` |

Pacing (read): the denonavr library waits for the reply with the same prefix, up to 2 s.
Send no more than one command each 100 ms. If nothing arrives for 30 s, send `PW?`. If nothing arrives for 60 s, reconnect.

### HTTP (tested, read-only)

- `GET /goform/formMainZone_MainZoneXmlStatusLite.xml` gives power, input, volume and mute.
- `POST /goform/AppCommand.xml` works on port 80. Port 8080 does not work on this model.
- `GET /goform/formiPhoneAppDirect.xml?<command>` sends a telnet command over HTTP. This was read, not tested.
- HTTP has no push events. Use it only as a fallback.

### Firmware

The AVR has `3700-4058-3040`. AVForums owners report this as the newest version for the AVR-X2300W.
Denon gives no download or release notes, so this is not confirmed.

## CEC

CEC (Consumer Electronics Control) carries commands and state over the HDMI cables.

### On the Pi (tested)

- The Pi 4 has the kernel CEC driver: `/dev/cec0` (HDMI 0) and `/dev/cec1`. The group is `video`.
- moonlight-qt does not use CEC. It has no libcec and no CEC device open.
- `cec-client` (libcec 7.0.0) is installed. `cec-ctl` is not installed, and apt has no `v4l-utils` on this image.
- `cec-client -s` does not wake devices and does not make the Pi the active source. Use it for scans.
- To send several messages, run `cec-client -d 8 -t r` without `-s`. Wait about 3 s for it to register, send the `tx` lines, and end with `q`. Without `q`, it does not exit.
  `-d 8` logs the traffic: `<<` is a message that the Pi sends, `>>` is a message that it receives.

### What CEC gives (tested)

- **Power state** for each device: on or standby.
- **Active source**: the device that is live. The Switch and the Sky puck claimed it when they were live.
  The Pi does not claim it, so `AUX2` shows no active source.
- **Names**: each device gives a name, for example `Sky`, `NintendoSwitch`, `BD`.
- **Devices in deep standby leave the bus.** The Sky puck and the Switch do this.
  So "not on the bus" means "off" for those devices.
- The Sky puck reported "standby" while it was awake but not live. When it was live, it reported "on".
- With everything off, the projector, the AVR, the Blu-ray player and the Google TV still answer, with "standby".
- The Switch needs **Match TV Power State** on to use CEC. This setting is on. The Switch was on the bus only on the second scan after it woke.

### Rules for the client

1. **Use a recording device address (1, 2 or 9).** CEC has only three playback addresses (4, 8 and B).
   With Sky, the Blu-ray player and the Switch awake, all three were in use, and the Pi could not join as a playback device.
2. **Find each device by its HDMI path or its name, not by its logical address.** The addresses move as devices wake.
3. Do not claim the active source and do not wake devices, except when the user asks for it.
4. Use the kernel CEC API from Go with `syscall` ioctls: `CEC_ADAP_S_LOG_ADDRS`, `CEC_S_MODE`, `CEC_TRANSMIT`, `CEC_RECEIVE`, `CEC_DQEVENT`.
   This needs no cgo and no third-party module.
5. Listen for `Active Source`, `Report Power Status` and `Routing Change`. Poll the power state of each known path at an interval, because some devices do not announce a change.
6. Answer `Give OSD Name`. The Sky puck asks the Pi for its name.

### Remote keys (tested on the Sky puck only)

CEC `User Control Pressed` sends a remote key to one device. The Epson guide lists play, pause, stop, skip and volume as "Connected Devices Operations", so the bus carries them.

- The Sky puck **ignores** the keys. Pause (`0x46`) and Play (`0x44`) did nothing while a program played.
  The puck sent no `Feature Abort`, so CEC gives no sign that a key failed.
- Test the Google TV, the Blu-ray player and the Switch before the deck depends on CEC keys for them.

## Epson EH-TW7100

- CEC works now. It reports on or standby. Its vendor and CEC version are "unknown".
- When the projector turns on, its 12 V trigger lowers the screen. tally does nothing for the screen. The screen also accepts IR and RF.
- The EH-TW7100 guide names the **ELPAP10** wireless LAN unit (802.11b/g/n, 2.4 GHz only, channels 1, 6 and 11).
  It joins a home network in "Advanced" connection mode. Dan plans to buy one (about £25).
- With **Extended → Standby Mode → Communication On**, the projector "can be monitored over a network" in standby.
- The guide does not mention PJLink, ESC/VP.net or web control. Epson business projectors use PJLink on TCP 4352 and ESC/VP.net on TCP 3629. Test both when the ELPAP10 arrives.
- The home access points use WPA2-PSK with AES (`psk2+ccmp`), optional management frame protection, and 802.11r. A 2015 device supports this.
  If 802.11r stops the ELPAP10 from connecting, add a second 2.4 GHz SSID without 802.11r. Do not weaken the main network.
- RS-232C is on the projector. The cable run to the ceiling is about 5 m. RS-232 at 9600 baud works well over that length.
  Use thin Cat5 and RJ45-to-DB9 adapters if this becomes necessary. Epson usually needs a crossed (null modem) cable.

## Sky Stream puck

### Network (tested)

- MAC address `04:b8:6a:1c:2b:c3`. The vendor prefix `04:b8:6a` is SKY UK LIMITED. The house has two more Sky devices with that prefix, in other rooms.
- When awake, the puck announces `_rdk-rics._tcp` on port 8091 over mDNS, with the name "Cinema room [1C:2B:C3]".
  The record has `wol_mac=04:b8:6a:1c:2b:c3`, `wol_ip`, `wol_ri=500` and `wol_to=10000`.
  Read as: send a Wake-on-LAN packet each 500 ms for up to 10 s.
- Sky gives no local API for Stream. The Home Assistant Sky integration supports Sky+ HD and Sky Q only.
- A reverse-engineered protocol exists (`jatatech/sky_stream_remote`): a WebSocket on port 8091 with mutual TLS.
  It uses a client certificate and key taken from Sky's remote app. **Do not use it**: it presents Sky's credentials as if tally were their app, and the certificate expires on 30 April 2027.

### Power states (tested)

The puck has three states. Each method works in some states only.

| State | Ping | CEC | Picture |
|---|---|---|---|
| On | answers | "on", and the active source when live | yes |
| Light standby | answers | "standby" | no |
| Deep standby | silent | not on the bus | no |

| Method | Result |
|---|---|
| Wake-on-LAN, broadcast to `10.0.0.255:9` | Deep standby → light standby, in about 6 s. **It does not turn on the picture.** |
| Wake-on-LAN in light standby, broadcast or to `10.0.0.239` ports 9 and 7 | No change |
| CEC Standby (`14:36`) to the puck | On → light standby. Works. |
| CEC "Power On Function" (`0x6D`) and "Power" (`0x40`) keys | No change |
| CEC Set Stream Path to `1.1.0.0` (`1F:86:11:00`) | No change |

- After a CEC Standby, the puck stayed in light standby for at least 70 s. In a later test it went to deep standby within a few minutes.
- So ping is not an "off" signal. Use the CEC power status for the key state.
- **No tested method goes from standby to on.** The IR power code is the next test.

The first Wake-on-LAN test reported "on" and the active source. Nobody was in the room, so the cause is not known. The second test, with Dan in the room, stayed in standby for 2 minutes.

### IR (read, not tested)

There are no official IR docs. A post on the HACF forum gives Pronto codes for the puck. A hifi-remote post agrees on the protocol.

- **Protocol: RC6 mode 6, 28 bits, 36 kHz.** Device `0x00`, sub-device `0x816` (2070), then an 8-bit command.
- **Sky Q codes do not work on the puck** (hifi-remote).
- The Linux kernel encodes RC6 mode 6 with 20, 24 and 32 bits only. tally must build the 28-bit pulses itself.
- Forum users say that the Sky Stream remote changes to IR mode when you hold 4 and 6 together. This is not confirmed.

| Button | Command |
|---|---|
| Play/Pause | `0x3E` |
| Up, Down, Left, Right | `0x58`, `0x59`, `0x5A`, `0x5B` |
| OK | `0x5C` |
| Back | `0x83` |
| Digits 0 to 9 | `0x00` to `0x09` |
| "+" | `0x30` |
| "Colour", "…" | `0x2F`, `0x2C` |
| Home | not known: its decode does not fit the pattern |

- **The page has no power code for the puck.** Its Power, Mute and Volume codes use NEC at 38 kHz with other addresses, so they are for a TV or a soundbar. Sky Q uses `0x0C` for power. Try `0x0C` with sub-device `0x816`. This is a guess.
- The page has no Stop, Rewind, Fast Forward or Channel codes.

### IR sender

Dan has an old Microsoft MCE USB IR transceiver. This is the first choice.

- The Linux driver `mceusb` supports send and receive. It gives `/dev/lirc0`, and the carrier can be set to 36 kHz.
- It sends through IR emitter leads on 3.5 mm jacks only. The unit itself has no emitter. Put one lead on the puck's IR sensor.
  If the leads are lost, a replacement MCE emitter lead is cheap. An IR LED on a 3.5 mm mono plug also works.
- It can learn. Use it to capture the real power code from the Sky remote in IR mode.
- tally writes pulses to `/dev/lirc0` with file writes and one ioctl for the carrier. This needs no new dependency.
- The unit is also an input device. moonlight-qt opens all input devices, so it can see the received keys.

Other choices: an IR LED and a transistor on a Pi GPIO pin (`gpio-ir-tx`), a Broadlink RM4 mini, or the Harmony Hub's local API. The Harmony Hub has no puck codes if it was set up for Sky Q.

## Lights and blinds (later)

- Dan has IKEA lights on a **TRÅDFRI gateway**.
- The gateway has a local protocol: CoAP over DTLS on UDP port 5684. A key is made once with the code on the gateway. After that, no cloud is used.
- Go's standard library has no DTLS. `pion/dtls` is the only good Go library, and it breaks tally's dependency rule.
  So use a command key first, for example `coap-client` from libcoap.
- IKEA replaced TRÅDFRI with DIRIGERA, which has an HTTPS API. Go supports that with the standard library.
- Electronic blinds can come later. No model is chosen.

## Design

### Where tally runs

- tally runs on the Moonlight Pi, as a system service.
- The Pi runs Raspberry Pi OS (Debian 13, aarch64), built by nix-raspios-imagebuilder from `nix-config/hosts/moonlight`.
  The home-manager module does not apply. The image installs the binary, a systemd unit and a udev rule through its `files` option.
- The tally user needs the `video` group for `/dev/cec0`, access to the deck's hidraw device, and access to `/dev/lirc0`.
- The arm64 release binary is 8.5 MB, stripped.

### The deck

- The deck is a second Stream Deck +, with a long USB cable to the Pi. Dan says the distance is short enough for a cable.
  A passive USB 2.0 cable works up to 5 m. An active cable works up to about 10 to 15 m.
- The deck declares 500 mA (2.5 W) at most. This was read from USB on dan-desktop, not measured. A USB-C power meter gives the real value.
- Wireless choices were considered: a Pi Zero with a battery, the Elgato Network Dock, the Mirabox and AJAZZ decks, an M5Stack Dial, and the Unfolded Circle Remote 3.
  The Stream Deck + on a cable is the choice for now. A battery gives an evening, not a week.

### Signals

| Signal | Source | Used for |
|---|---|---|
| Live input | Denon `SI` | Which input key is bright |
| Device power | CEC power state, or "not on the bus" | Normal or dim |
| Volume and mute | Denon `MV`, `MU` | The volume dial and its panel |
| Sound mode | Denon `MS` | A dial or a mode |
| Projector power | CEC now, later PJLink or ESC/VP.net | Warm-up and cool-down |
| Active source | CEC | Where play and pause go |

The Denon input is the main signal for "live". CEC active source is not reliable on this bus, because the Pi does not claim it.

### Key states

| State | Signal | Look |
|---|---|---|
| Live | The Denon input is this device | Bright, full colour |
| On | CEC says on, and the device is not live | Normal |
| Waking | A press started the device, and CEC does not say on yet | Pulse or a "waking" face |
| Asleep | CEC says standby, or the device is not on the bus | Dim |
| Unknown | No reply from the AVR | Grey, with the word OFFLINE |

### Layout (decided by Dan)

| | 1 | 2 | 3 | 4 |
|---|---|---|---|---|
| **Top row** | Sky | Google TV | Blu-ray | All off |
| **Bottom row** | Switch | PC (Moonlight) | PlayStation | Lights (later) |

All off is at the end of the top row, away from the input keys. Dan confirmed this.

- **An input key does everything.** For Sky:
  1. Turn on the Denon (`PWON`), and select the input (`SISAT/CBL`).
  2. Turn on the projector over CEC. Its 12 V trigger lowers the screen.
  3. Wake the device. For Sky: Wake-on-LAN, then the IR power code when it is known.
- **All off:** a CEC Standby to each device, or one broadcast, then `PWSTANDBY` to the Denon. Later, protect it with a long press.
- **Icons:** each key has a logo. tally reads the icon files from paths in the config. The logos stay in Dan's config, not in the public tally repository, because they are trademarks. Mock up the keys in 3 or 4 styles first.
- **Dial 1:** AVR volume. The panel shows the level and the mute. A press mutes.
- **Dial 2:** play and pause to the live device. A turn skips.
- **Dial 3:** sound mode. A press steps through the modes.
- **Dial 4:** free. Later the projector or a "more" mode.
- **Modes:** a press of two dials opens the advanced settings, as on the desk deck.
- **Sleep:** the deck sleeps when the projector is off. There is no GNOME on the Pi.

## Plan

1. Build the building blocks in `building-blocks.md` that this deck needs: the source and action contracts, and a platform with no desktop.
2. Add the `denon` driver: one telnet connection, push events, reconnect with backoff, and a fake for tests.
3. Add the `cec` driver: kernel ioctls, a recording device address, devices by HDMI path, and recorded messages for tests.
4. Add the `wol` action and the `ir` driver: RC6 pulses to `/dev/lirc0`.
5. Add the Pi to the moonlight image: the binary, the system unit, the udev rule and the groups.
6. Mock up the keys. Make the layout. Test it with Dan.
7. When the ELPAP10 arrives, test PJLink and ESC/VP.net. Add a projector source if one works.

## Next tests

1. Plug the MCE USB IR unit into the Pi. Check that `mceusb` loads and that `/dev/lirc0` appears.
2. Capture the Sky remote's power and play/pause codes in IR mode. Compare them with the table.
3. Send the power code to the puck in light and deep standby. Dan watches the screen.
4. Test CEC play and pause on the Google TV and the Blu-ray player.
5. Test PJLink and ESC/VP.net on the projector when the ELPAP10 arrives.

## Open questions

None now. "Next tests" gives the work that is still open.
