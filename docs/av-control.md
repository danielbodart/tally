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
| Denon AVR-X2300W | Ethernet, `10.0.0.164` | Telnet protocol on TCP 23, HTTP on port 80 | Input, power, volume, mute, sound mode, with push events |
| Epson EH-TW7100 projector | HDMI from the AVR | CEC now. Later Wi-Fi with the ELPAP10 unit. RS-232C is possible. | On or standby over CEC |
| Sky Stream puck | AVR HDMI 1 | CEC when awake. IR for keys. | On or standby over CEC, only when awake |
| Sony Blu-ray player | AVR HDMI 3 | CEC | On or standby |
| Nintendo Switch | AVR HDMI 4 | CEC when awake | On or standby, only when awake |
| Google TV ("Play Room TV") | AVR HDMI 5 | CEC | On or standby |
| Moonlight Pi (Raspberry Pi 4) | AVR HDMI 6, Ethernet | Runs tally | Itself |
| PlayStation (visits only) | AVR input `DVD` | Not tested | Not connected now |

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
- `cec-client` (libcec 7.0.0) is installed. `cec-ctl` is not installed.
- `cec-client -s` does not wake devices and does not make the Pi the active source. Use it for tests.

### What CEC gives (tested)

- **Power state** for each device: on or standby.
- **Active source**: the device that is live. The Switch and the Sky puck claimed it when they were live.
  The Pi does not claim it, so `AUX2` shows no active source.
- **Names**: each device gives a name, for example `Sky`, `NintendoSwitch`, `BD`.
- **Devices in deep standby leave the bus.** The Sky puck and the Switch do this.
  So "not on the bus" means "off" for those devices.
- The Sky puck reported "standby" while it was awake but not live. When it was live, it reported "on".

### Rules for the client

1. **Use a recording device address (1, 2 or 9).** CEC has only three playback addresses (4, 8 and B).
   With Sky, the Blu-ray player and the Switch awake, all three were in use, and the Pi could not join as a playback device.
2. **Find each device by its HDMI path or its name, not by its logical address.** The addresses move as devices wake.
3. Do not claim the active source and do not wake devices, except when the user asks for it.
4. Use the kernel CEC API from Go with `syscall` ioctls: `CEC_ADAP_S_LOG_ADDRS`, `CEC_S_MODE`, `CEC_TRANSMIT`, `CEC_RECEIVE`, `CEC_DQEVENT`.
   This needs no cgo and no third-party module.
5. Listen for `Active Source`, `Report Power Status` and `Routing Change`. Poll the power state of each known path at an interval, because some devices do not announce a change.

### Play and pause (read, not tested)

CEC `User Control Pressed` with `Play` (0x44), `Pause` (0x46) and others goes to the active source.
The Epson guide lists play, pause, stop, skip and volume as "Connected Devices Operations", so the bus carries them.
Test each device. Sky and Google TV are the most important.

## Epson EH-TW7100

- CEC works now. It reports on or standby. Its vendor and CEC version are "unknown".
- The EH-TW7100 guide names the **ELPAP10** wireless LAN unit (802.11b/g/n, 2.4 GHz only).
  It joins a home network in "Advanced" connection mode.
- With **Extended → Standby Mode → Communication On**, the projector "can be monitored over a network" in standby.
- The guide does not mention PJLink, ESC/VP.net or web control. Epson business projectors use PJLink on TCP 4352 and ESC/VP.net on TCP 3629. Test both when the ELPAP10 arrives.
- The home access points use WPA2-PSK with AES (`psk2+ccmp`), optional management frame protection, and 802.11r. A 2015 device supports this.
  If 802.11r stops the ELPAP10 from connecting, add a second 2.4 GHz SSID without 802.11r. Do not weaken the main network.
- RS-232C is on the projector. The cable run to the ceiling is about 5 m. RS-232 at 9600 baud works well over that length.
  Use thin Cat5 and RJ45-to-DB9 adapters if this becomes necessary. Epson usually needs a crossed (null modem) cable.

## Sky Stream puck

- CEC: **Settings → Startup & Standby → HDMI Control** must be on. The default is on.
- Sky gives no local API for Stream. The Home Assistant Sky integration supports Sky+ HD and Sky Q only.
- A reverse-engineered protocol exists (`jatatech/sky_stream_remote`): a WebSocket on port 8091 with mutual TLS.
  It uses a client certificate and key taken from Sky's remote app. **Do not use it**: it presents Sky's credentials as if tally were their app, and the certificate expires on 30 April 2027.
- For keys that CEC does not carry, use IR. Options: an IR LED on the Pi GPIO (`gpio-ir-tx` and `ir-ctl`), a Broadlink RM4 mini, or the Harmony Hub's local API for keys it already knows. None of these is tested.

## Design

### Where tally runs

- tally runs on the Moonlight Pi, as a system service.
- The Pi runs Raspberry Pi OS (Debian 13, aarch64), built by nix-raspios-imagebuilder from `nix-config/hosts/moonlight`.
  The home-manager module does not apply. The image installs the binary, a systemd unit and a udev rule through its `files` option.
- The tally user needs the `video` group for `/dev/cec0` and access to the deck's hidraw device.
- The deck connects to the Pi with a long active USB cable. A passive USB 2.0 cable works up to 5 m.

### Signals

| Signal | Source | Used for |
|---|---|---|
| Live input | Denon `SI` | Which input key is bright |
| Device power | CEC power state, or "not on the bus" | Normal or dim |
| Volume and mute | Denon `MV`, `MU` | The volume dial and its panel |
| Sound mode | Denon `MS` | A dial or a mode |
| Projector power | CEC now, later PJLink or ESC/VP.net | The power key, with warm-up and cool-down |
| Active source | CEC | Where play and pause go |

The Denon input is the main signal for "live". CEC active source is not reliable on this bus, because the Pi does not claim it.

### Key states

| State | Signal | Look |
|---|---|---|
| Live | The Denon input is this device | Bright, full colour |
| On | CEC says on, and the device is not live | Normal |
| Asleep | CEC says standby, or the device is not on the bus | Dim |
| Unknown | No reply from the AVR | Grey, with the word OFFLINE |

### Layout (first draft)

- **Keys:** Sky, Google TV, Switch, Blu-ray, PC, and one "all off" key. Two keys stay free for the PlayStation and the projector power.
- **Dial 1:** AVR volume. The panel shows the level and the mute. A press mutes.
- **Dial 2:** play and pause to the active source. A turn skips.
- **Dial 3:** sound mode. A press steps through the modes.
- **Dial 4:** free. Later the projector or a "more" mode.
- **Modes:** a press of two dials opens the advanced settings, as on the desk deck.
- **Sleep:** the deck sleeps when the projector is off. There is no GNOME on the Pi.

Mock up the layout before it is built.

## Plan

1. Build the building blocks in `building-blocks.md` that this deck needs: the source and action contracts, and a platform with no desktop.
2. Add the `denon` driver: one telnet connection, push events, reconnect with backoff, and a fake for tests.
3. Add the `cec` driver: kernel ioctls, a recording device address, devices by HDMI path, and recorded messages for tests.
4. Add the Pi to the moonlight image: the binary, the system unit, the udev rule and the groups.
5. Make the layout. Test it with Dan.
6. When the ELPAP10 arrives, test PJLink and ESC/VP.net. Add a projector source if one works.
7. If a device ignores the CEC keys, add IR.

## Open questions

1. Which device keys does Dan want, and in which order?
2. Does the Sky puck accept CEC play and pause?
3. Is IR necessary at all? If yes, which sender: a GPIO LED, a Broadlink, or the Harmony Hub?
4. How long is the USB cable from the Pi to the sofa?
