# The Harmony remote

tally has a second program, `tally-remote`. It runs on a Logitech Harmony touchscreen remote, in place of the software of Logitech.
The aim is a remote that shows the keys of the deck, and that controls the play room through tally.
The program is in [`remote/`](../remote/). It is Zig. tally itself stays Go.

This document gives the state, the hardware facts, the design rules, the messages, and the way to install and to recover.
[`av-control.md`](av-control.md) gives the devices and the layout of the play room.

## State

### What works now

These parts run on one remote, a Harmony Ultimate One:

- The program is a player: it shows the pages that tally sends, and it sends the touches and the hard keys. See [The screen is a player](#the-screen-is-a-player).
- `tally sim` shows the pages of the AV deck and controls a simulated room. **It switches no real device.**
- The messages are encrypted, on the cable too. See [The secure link](#the-secure-link).
- The IR signals that tally names for a hard key. The remote sends them when tally does not answer.
- The display and the key lights go off after 30 s. A key wakes them and also works. A touch only wakes them.
- While a press that began on the remote runs, the display stays on. The 30 s start again at the end of the press.
  This stops when tally is silent for 3 s, and 10 minutes after the last key or touch. A press on the deck has no effect on it.
- Deep sleep on battery. A key or a lift of the remote ends it.
- An info screen: battery, memory, storage, Linux, radio version, speed and tilt. Hold Info for 0.5 s to open it.
- A trackpad that moves the pointer of a computer over the USB network, and a keyboard. The PC source has a key for each of them.
- A gamepad with the tilt as its stick, in the simulation. See [The gamepad](#the-gamepad). Nobody tried it on the real remote.
- Vibration for a tap, a hold and a source that is live.
- The "find me" alert, in the simulation. See [Find the remote](#find-the-remote).

The remote can start the program by itself, with a fallback to the last good version. See [The start from flash](#the-start-from-flash).
This start works in the simulation, and the starter ran on the real remote from RAM. It is not installed on the remote yet. Until then, the program runs from RAM, and a restart removes it.

### What is only planned

- A test of `tally sim` with the real remote. Until now, only a simulated remote used it.
- The remote on the real play room. The daemon starts it only with `--surfaces`.
- A computer for the trackpad, the keyboard and the gamepad. Only `tally sim --mouse` has them, on its own computer.
- The radio. No message went over the air yet.
- The first install of the start from flash on the real remote.

## Terms

- **Hard key**: a physical key of the remote.
- **Page**: one screen of the touchscreen. A swipe to the left or right shows the next page.
- **Carrier**: the path of the messages, the USB cable or the radio.
- **Dongle**: a USB radio, the Nordic nRF52840 Dongle (PCA10059). It takes the place of the Harmony Hub.
- **Stock**: the software of Logitech.
- **Deep sleep**: suspend to RAM. The processor stops.

## Hardware

The remote is a Harmony Ultimate One, skin 102. A skin is the model number that Logitech uses.
"Measured" means measured on this remote. "Harmony-NG" means that the fact comes from the documents or the source of
[Harmony-NG](https://github.com/Harmony-NG/harmony-ng), often from a test on another model.

| Part | Facts | Source |
|---|---|---|
| Processor | ARM926EJ-S, ARMv5TE, no floating point unit, no atomic instructions | Measured |
| Memory | About 60 MB for Linux, about 43 MB free with this program | Measured |
| Storage | About 37 MB free on the data volume | Measured |
| Screen | 240 × 320, RGB565, 36.6 × 48.8 mm (a review gives the size). About 70 refreshes a second | Measured, but not the size |
| Touch | Synaptics TM2176, 0 to 782 across and 0 to 1009 down, 79 reports a second, two fingers | Measured |
| Hard keys | 27 keys, plus the touch keys Star and Home below the screen | Measured in part |
| Radio | TI CC2544, 2.4 GHz, firmware 72.00. It answers in less than 4 ms. It has no paired Hub | Measured |
| Motion | LIS3DH, three axes. It gives tilt and movement | Measured |
| Vibration | DRV2605 | Measured |
| IR | A transmitter at `/dev/ir`. The kernel also offers a receiver, which is not tested | Measured |
| Gyroscope | None found: the stock kernel has no driver, and a bus scan found no other sensor. So the remote cannot point like a laser | Measured |
| Battery gauge | The STC3115 does not answer. It is probably not fitted | Measured |
| Bluetooth, USB host | None. The USB port only takes power and acts as a device | Harmony-NG kernel |

### Screen

- The frame buffer has three pages. On Linux 6.18, the hardware often does not show the page that the kernel reports.
  The program reads the address in the LCD controller, and draws in that page.
- On Linux 6.18, a change of page waits up to two refreshes and can break the picture ("Sync lost").
  So the program draws in RAM, waits for the refresh, then copies the picture.
- A full frame takes 3.8 ms to draw and 3.8 ms to copy. A scroll shows 66 to 70 frames a second.
  A swipe between two pages takes 7.7 ms to draw, and shows 69 frames a second.
- **Check the memory that the hardware reads.** A log that says "drawn" is not proof.

### Touch

The kernel driver reports one finger. The program reads both from the chip: 11 bytes at I2C address `0x20`, register `0x15`.

| Byte | Meaning |
|---|---|
| 0 | Status: bits 0 and 1 for finger 1, bits 2 and 3 for finger 2 |
| 1, 2 | Finger 1: bits 11 to 4 of X, then of Y |
| 3 | Finger 1: bits 3 to 0 of Y (high half) and of X (low half) |
| 4 | Finger 1: the width in Y (high half) and in X (low half) |
| 5 | Finger 1: the pressure |
| 6 to 10 | Finger 2, in the same form |

- Do not read register `0x14`. That read clears the interrupt of the kernel driver.
- One millimetre is about 21 units.
- A finger rolls when it lands and lifts. A movement of less than 42 units (2 mm) is not a slide.
- The driver of Linux 6.18 can miss the lift of a finger. After 2 s with no report, the program resets the driver through `inhibited`.

### Hard keys

The keys come from `/dev/input/event0`. These are the Linux key codes:

| Key | Code | Key | Code | Key | Code |
|---|---|---|---|---|---|
| Power | 116 | Volume + | 115 | Play | 207 |
| Up | 103 | Volume - | 114 | Pause | 119 |
| Down | 108 | Mute | 113 | Stop | 128 |
| Left | 105 | Channel + | 402 | Record | 167 |
| Right | 106 | Channel - | 403 | Rewind | 168 |
| OK | 352 | Menu | 139 | Forward | 159 |
| Back | 412 | Info | 358 | Red | 398 |
| Exit | 174 | Guide | 395 | Green | 399 |
| Star | 364 | DVR | 389 | Yellow | 400 |
| Home | 102 | | | Blue | 401 |

- The log of this remote shows Power, Up, Down, Right, OK, Back, Exit, Menu, Star and Home. The other codes come from Harmony-NG.
- One touch of Star or Home can come as two or three presses. They come from the touch driver, on `/dev/input/event2`.
- `EVIOCGKEY` deletes the key events that wait on the same connection. Use a second connection to read the state of the keys.

### Motion sensor

The sensor sits a quarter turn from the screen. On the screen, right is the Y of the sensor and up is its X.
`turned` in `remote/src/info.zig` does this for the info screen and for the gamepad.

### Vibration

The chip resets when a pulse starts less than 2 ms after the last one ended. The kernel driver causes this when two pulses overlap.
After a reset, the chip has the settings of another motor type, and the pulse is about 10 times weaker.
So the program never overlaps pulses. It checks register `0x1a` (`0xba` is right) before each pulse, and restores the settings.

### Infrared

- The Sky codes match the captures of the real Sky remote. `remote/src/testdata` has the captures.
- On Linux 6.18, the driver can stop between two chained transfers (Harmony-NG issue 786).
  So the program sends one transfer at a time, and later presses wait in a queue.
- The first send after a start takes about 55 ms, because the driver waits. Later sends start in 4 to 7 ms on the stock kernel.

### Power

- The battery has only a voltage. The percentage comes from a curve of Harmony-NG, minus 0.10 V on USB.
- The display goes off with its own light and the key lights. The boot loader leaves the key lights on, while Linux reports 0. Write 0 to switch them off.
- **A long, thin USB cable can carry data and too little power.** The remote then reports "battery", does not charge, and sleeps on the cable.
  A 6 inch cable gives power. The same cable on an extension gave power at first, and later the remote reported "battery" again.

| State | Battery current | Battery life | Source |
|---|---|---|---|
| Display off, LCD controller on | 101 mA | 13 hours | Harmony-NG, an Elite |
| Display and LCD controller off | 32 mA | 40 hours | Harmony-NG, an Elite |
| Mostly deep sleep | 17 mA | 3 days | Harmony-NG, an Elite |

The battery life of this remote is not measured.

### Deep sleep

- The program starts it with `mem` in `/sys/power/state`, 2 s after the display goes off. The driver refuses it on USB power.
- The power source can say "battery" for a moment while the cable is in. The program waits for 10 s of battery without a break.
- A key, a movement and an hourly alarm wake the remote. A touch does not.
- To go in and out takes 0.41 s. The key that wakes the remote also does its function.
- The radio is off in deep sleep. tally cannot wake the remote.

#### A shorter alarm for the "find me" alert

The alert cannot start while the remote is in deep sleep. It could start at the next alarm, if the key waits that long. This does not exist.
After an alarm, the remote is awake for about 2.4 s at 32 mA. Each alarm thus costs 0.02 mAh. These numbers come from an Elite, and are an estimate.

| Alarm | Longest wait | Cost each day | Compared with 17 mA |
|---|---|---|---|
| Each hour (now) | 1 hour | 0.5 mAh | Less than 1% |
| Each 5 minutes | 5 minutes | 6 mAh | 1.5% |
| Each minute | 1 minute | 31 mAh | 8% |

An hour is too long to wait. An alarm each minute agrees best with the 60 s of the alert.

## Design rules

These are Dan's decisions.

1. **No duplicates.** If a function has a hard key, the touchscreen does not show it. For example, no page shows the volume.
2. **The hard keys follow the live source.** The arrows go to Sky when Sky is live, and to the Blu-ray player when it is live.
3. **A swipe to the left or right shows the next page.** It is equal to one turn of the controls dial of the deck.
   The pages wrap round, as the dial does.
4. **A page is at least 80% full.** One screen shows about 5 keys. A group of controls starts a new page only when the page before it is that full, and when the new page also gets that full.
   If not, the group stacks below on the same page. The page Progress is an exception, because it comes and goes. A key that shows in part at the bottom tells that there is more.
5. **The skip keys have two functions.** A short press is Previous or Next. A hold is Rewind or Forward.
6. **The first page has the keys of the deck**, two across. The order is row 1 and then row 2 of the deck, from left to right.
7. **A small black gap** of 4 pixels is between two keys, as on the deck. Each key is thus 116 × 116.
   A key that is alone in the last row of its group takes the whole row: 236 × 116. The icon and the words keep their size.
8. **The look is the look of the deck**: the same faces, colours, states and fonts.
9. **A page that is too tall scrolls up and down.**
10. **tally drives the screen.** The program on the remote only plays what tally sends.
11. **Each surface is independent.** The deck and the remote share only the state of the devices and the work queue.

The keys of the deck give this list:

| Left | Right |
|---|---|
| Sky | Google TV |
| Blu-ray | All off (not on the remote: Power does it) |
| Switch | PC |
| PlayStation | Lights |

### Considered and not chosen: a concertina

A concertina is one long list with the groups of controls collapsed. A tap opens a group.
Dan prefers the swipe. It is the same movement as the dial, so the deck and the remote work alike, and it can wrap round.
Rule 1 also leaves few pages, so there is little to collapse.

### Where each control goes

This table gives the surface `sofa` of `examples/avdeck/layout.json`. See [The config of a surface](#the-config-of-a-surface).

| Source | Controls of the deck | Hard keys | Touchscreen |
|---|---|---|---|
| All | Dial: Volume, push to mute | Volume +, Volume -, Mute | |
| All | Dial: Input | | Nothing: the keys of the first page select the source |
| All | Dial: Brightness (of the deck) | | Nothing |
| All | Key: All off (hold) | Power, a short press | |
| Sky | Navigation | Arrows, OK, Back | |
| Sky | Play: Play, Home, Colours, Options | Play and Pause, Home and Exit, a colour key, Menu. Star sends the + key | |
| Google TV | Navigation | Arrows, OK, Back | |
| Google TV | Transport: Rewind, Play, Forward, Stop | Rewind and Forward (hold), Play and Pause, Stop | |
| Google TV | Transport: Prev, Next | Rewind and Forward, short press | |
| Google TV | Menus: Home, Info | Home, Info | |
| Blu-ray | Navigation | Arrows, OK, Back | |
| Blu-ray | Transport: Rewind, Play, Forward, Stop | Rewind and Forward (hold), Play and Pause, Stop | |
| Blu-ray | Transport: Prev, Next | Rewind and Forward, short press | |
| Blu-ray | Menus: Home, Top menu, Pop-up | Home | Page of the source |
| All but idle | Sound: Sound mode | | Page of the source |
| PC | | | Trackpad, Keyboard and Gamepad |
| Idle | Nothing live: text and status | | Status page (proposal) |

- Sky has one colour key, so all four colour keys send it.
- Each source then has two pages: the first page, and one page of the source, with its name as the title. This page scrolls.
- The list of the first page has no All off, because Power does it (rule 1).
- The CEC keys and the sound modes are not tested on the devices. See `av-control.md`.

### The config of a surface

The top-level field `surfaces` is optional. It is an object from a name to a surface.

| Field | What it does |
|---|---|
| `kind` | `harmony`: a remote with a touchscreen and hard keys. |
| `listen`, `remote` | The UDP addresses of tally and of the remote on the cable. The defaults are `192.168.2.2:5578` and `192.168.2.1:5578`. tally gives a key to a remote at this address, so use only the address of the cable. |
| `home` | The ids of the keys of the first page, in order. The default is the first page of the deck. |
| `hard` | An object from a hard key to its functions, for all sources. |
| `items` | Items that the page of each source in `sources` gets, after its own. |
| `sources.<id>` | A source of the strip: `navigation`, `hard` and `items`. `{}` is a page with only the items of the surface. |
| `progress` | `open` (the default): the page Progress opens by itself. `page`: it is only there. |

- A hard key has `press`, `hold`, `repeat` and `signal`. `press` is an action, or `{"key": "All-off"}` for the press of that key, or its long press if it has no press.
- `signal` is the IR signal that the remote sends when tally does not answer. It names a device and a code of the `ir` section: `{"device": "sky", "code": "home"}`.
  The remote can send `rc6-6-28`, and `sirc-12` for device 1. See [`modules/ir.md`](modules/ir.md).
- `"navigation": true` gives the arrows, OK and Back the navigation of the source on the strip.
- A hard key of a source wins over the same key of the surface.
- An item is a button, a cycle, `{"key": id}`, or `{"app": "hid.trackpad", "label": "Trackpad"}`.
- Put items that belong together in a list of their own. Such a group follows rule 4.

### The keys, the failures and the apps

- A key that runs looks as on the deck: the word RUNNING, its colour, the dot and the ring. See "What runs" in the README.
- The times of a hold are those of the theme (`theme.gestures`), for an item and for a hard key.
- The key of a failed press shows the failure, as on the deck. A failed hard key makes the remote vibrate.
- When nothing is live, only the hard keys of the surface work.
- Exit closes each app. Back also closes the trackpad and the gamepad. On the keyboard, Back deletes.
- The keyboard has a page of letters and signs that scrolls, and a page of numbers. A swipe goes from one to the other.
- The computer must have the UK keyboard layout.
- An app also closes when its source is not live any more, and when the remote is silent for 3 s. It then releases all buttons.
- The volume keys work while an app is open. Power also works, but not in the gamepad.

### The gamepad

Hold the remote sideways, with its top to the right. The arrows are then under the left thumb, as on each gamepad.
The screen and the play keys are under the right thumb.

| Part of the remote | Gamepad |
|---|---|
| Turn it like a steering wheel | Stick left and right |
| Move the upper edge away from you, or to you | Stick up and down |
| Arrows, as you see them | Hat: Up is right, Right is down, Down is left, Left is up |
| OK | A, the main button |
| Screen, four zones | X and Y at the top, A and B below |
| Rewind, Forward | Left and right trigger |
| Record, Stop | Left and right shoulder button |
| Pause, Play | Select, Start |
| Guide | The button with the logo |
| Menu | The position of now is the centre of the stick |
| Volume, Mute | As before |
| Back, Exit | Close the gamepad |
| Power | Nothing |

- Power does nothing, because one short press switches the room off, and it is near the right thumb. Press Exit and then Power.
- The position at the start is the centre.
- The dead zone is 3 degrees, and the stick is at its end at 35 degrees. These numbers, the curve and the signs of the directions are at the top of `internal/modules/hid/gamepad.go`.
- The driver of the keys can report two or more keys at the same time. Nobody tested if the keys of this remote do, for example for two arrows.
- The screen reports only one finger, so only one zone works at a time. A zone and a hard key work together.
- The remote reads the sensor 100 times each second in the gamepad. Its filter adds about 15 ms.
- The remote does not vibrate in the gamepad, because the sensor feels it.
- The display stays on while the remote moves or a key changes, and for 60 s after that. Then the usual 30 s start.
- The gamepad is a third virtual device beside the mouse and the keyboard. It exists only while the app is open.
  Linux calls it a joystick, and SDL knows its buttons with no extra settings.
- When the app closes, all buttons go up and the stick goes to the centre.

### Find the remote

The action `surface.find` helps you to find a remote that is lost in the room. Its argument is the name of the surface. A key of each surface can use it:

```json
{
  "id": "Find",
  "label": "Find",
  "press": { "task": "Find the remote", "do": [{ "action": "surface.find", "args": ["sofa"] }] }
}
```

- The remote vibrates with long pulses. Its screen is white and at full light. The screen and the key lights flash, less than 2 times each second.
- The key shows RUNNING until the alert ends. The work queue shows the task.
- To end it, touch the remote, press one of its keys or lift it. That touch or key does nothing else.
- You can also press the key again.
- After 60 s, the press fails with "nobody found it".
- In deep sleep the remote has no link. The press then fails at once with "the remote sleeps". A cable that is out gives the same text.
- The alert is a press as each other: with `theme.strip.progress`, it takes the work queue. So it stops a press that runs, and a new press with steps stops it.

The sensor also feels the vibration. So the remote looks for a lift only between two pulses, from 0.1 s after a pulse. This is not tested on a real remote.

### The page Progress

This page shows the work queue: the same tasks as on the strip of the deck, in the same order, for the same time.
Only the layout differs: the tasks are rows. The rows are a log: the tasks that wait, then those that run, then those that ended. See "The work queue" in [`modules/strip.md`](modules/strip.md).
With no `theme.strip.progress`, it shows only a press that failed, as the strip does.

- Each press on the remote with more than one step opens the page: a key, a hold, an item, a hard key such as Power.
- While such a press runs, the display stays on.
- After a good end, all the tasks stay for `theme.strip.holdMs`. Then the remote goes back to the page before.
- After a failure, the page stays, and no time ends it. A person can swipe away from it and come back.
  It goes when a new press with more than one step starts, or when the source becomes live after all.
  Other keys, such as the volume, do their work and keep the page.
- A failure does not keep the display on. The page is still there after the display comes on.
- If a person swipes away while the press runs, nothing pulls them back.
- A press on the deck adds the page and does not open it.
- Four tasks fit on the screen. The page scrolls to the others. It moves by itself to the tasks that run, until the person scrolls it.

### The trackpad and the swipe

The trackpad uses a slide in each direction to move the pointer. So a swipe in its middle cannot leave it.
The prototype has two ways out: a swipe that starts on the lowest 44 pixels, on the title of the page, and the Exit key.
Dan did not confirm this yet.

The gestures of the trackpad:

| Touch | Result |
|---|---|
| Slide | The pointer moves. A slow finger moves it less, to aim |
| Tap, double tap | Left click, double click |
| Hold still for 0.5 s, or a tap with two fingers | Right click |
| Slide two fingers up or down | Scroll |
| Hold OK and slide | Drag |

### Open questions

- Do Top menu and Pop-up of the Blu-ray player also get a hard key, such as Menu? They are on the page of the source now.
- Which hard key goes back to the first page? Home and Star have functions on Sky.
- Which page shows when the remote wakes?
- Must a page show the state of the room when nothing is live?

## Messages

The cable and the radio are two carriers of the same messages. In tally, one interface has two implementations.
The rest of tally does not know which one is in use.

### The size

**A frame has at most 25 bytes, with the encryption.** That is the payload of one application frame of the radio
(`docs/HARMONY_RF_PROTOCOL.md` of Harmony-NG, sections 3.1 and 3.2). The cable keeps the same limit.
A message has at most 15 bytes. A part of a block has 12 bytes of the block, and 3 bytes that tell its place. A block has at most 3072 bytes.
Thus a design that works on the cable also fits the radio.

### Principles

1. **Totals, not steps.** A message gives the total movement, or the count of clicks. The receiver takes the difference from the last one.
   So a lost message costs nothing when the next one comes. After a silence of 3 s, tally starts to count again, so that no old tap clicks.
2. **A repeat does no harm.** The sender sends the last state three more times, 30 ms apart, because no later message replaces it.
3. **A session number.** It changes when the program starts. The receiver then starts to count again, and does nothing for the first message.
4. **A sequence number.** The receiver ignores a message that is older than the last one.
5. **A hello.** The other side says hello each second. The remote answers at once, and learns where to send. After 3 s with no hello, the remote shows "No connection".

A key press must be sure and must come once. So each event has a number, `Seq`. The remote sends it again until the `Ack` of tally names the next number.
tally does each number once.

### The messages

`internal/player/wire` has the messages in Go, and `remote/src/wire.zig` has them in Zig.
Both read `internal/player/wire/testdata/messages.txt` in their tests, so that they do not drift apart.

| Direction | Message | Data |
|---|---|---|
| Remote to tally | Hello | Version, abilities, screen, battery, and what it shows |
| Remote to tally | Want | The parts of a block that it does not have, and a number for this load |
| Remote to tally | Event | A tap or a hold of an item, a hard key, or the end of the "find me" alert, with its age |
| Remote to tally | Pointer | The totals of the trackpad |
| Remote to tally | Tilt | The state of the gamepad: the keys that are down, the zone under the finger, and the tilt |
| tally to remote | Root | The newest book |
| tally to remote | Part | A part of a block, with the number of the load |
| tally to remote | Ack | The last event that tally has |
| tally to remote | Feedback | A vibration, or the start or the end of the "find me" alert |

tally drops an event that is older than 500 ms. The remote tells the age of the event.
A Hello and an Event also have the clock of the remote, in ms. So tally sees by its own clock that a frame was long on its way.
A Tilt has 13 bytes, and 23 bytes with the encryption. The remote sends it at once for a key or a finger. For a movement, 20 ms or more are between two messages.
A firewall drops the frames that the remote starts. So tally calls the remote each second.

### The secure link

`internal/player/secure` in Go and `remote/src/secure.zig` in Zig encrypt each frame. They sit between the session and the carrier.
Both read `internal/player/secure/testdata` in their tests.

#### What it protects

Somebody near the radio can receive each frame, and can send frames. That person cannot do these things:

- Read a message, for example a key of the keyboard page.
- Make a message, for example a key press or a page.
- Send an old message again. This is also true after a restart of tally or of the remote.

#### What it does not protect

- **Jamming.** The remote then shows "No connection", and a hard key sends its IR signal.
- **The remote itself.** A person who opens it, or who has SSH, can read its key.
- **The cable.** It gives a new key to the remote, and the key is not encrypted there. SSH over the same cable gives more.
- **The time and the length of each frame.** They tell when a person uses the remote, and if it is a press or a pointer. They also show the rhythm of typing.
- **Old frames after a theft of the key.** A person who recorded the frames and gets the key later can read them.
- **A short delay.** A person who blocks a frame can send it later, once. This needs a radio that blocks and receives at the same time.
  tally drops an event that comes more than 500 ms late, and ends a session after 3 s of silence.
  If the person holds all frames from the start of a session, tally cannot see the delay. Then the limit is 3 s.

#### The key

- Each remote shares one random key of 128 bits with tally. tally makes it.
- tally gives the key over the cable, at the first contact. There is no step for a person, and no PIN.
- A remote with a key of another tally also gets a new key over the cable. Both logs tell this.
- tally gives a new key at most once a minute, because each one is a write to flash. The key is for one address, and only for 10 s.
- tally takes a frame of the cable only from the network adapter that has the `listen` address. Only Linux can check this.
- If `listen` is `0.0.0.0`, tally takes frames from each adapter. Do not use it for a real remote.
- **A radio never gives a key.** A remote with no key, or with another key, has no link over a radio.
- There is no message without encryption. A program that does not encrypt gets no answer, and tally writes one line in the log.
- tally keeps the key in `$XDG_STATE_HOME/tally/remote-<surface>.key`. Only the user can read it.
- The remote keeps the key in `/mnt/data/tally-remote.key`. The last argument of the program gives another path.
- If the remote cannot write this file, it has no link. The screen shows "Cannot save the key".
- If somebody restores an old copy of this file, its count of the starts is too low. The cable then gives a new key. A radio cannot.
- To give a new key, delete the file on the remote, connect the cable, and start the program again.

#### The frames

The cipher is Ascon-AEAD128 (NIST SP 800-232). It is the fastest one on this processor that we measured: 11 to 12 µs for a frame.

| Frame | Byte 0 | Then | Tag |
|---|---|---|---|
| Message | `10` and 6 bits of the counter | 8 bits of the counter, then the encrypted message: 3 to 15 bytes | 8 bytes |
| Part | `11` and 6 bits of the counter | 8 bits of the counter, then the encrypted part: 4 to 15 bytes | 8 bytes |
| Open, from the remote | `0x21` | The fresh value of the remote, 16 bytes | 8 bytes |
| Accept, from tally | `0x22` | The fresh value of tally, 16 bytes | 8 bytes |
| Pair, from tally, on the cable only | `0x23` | The key, 16 bytes | None |

- The type of a part does not go, because its form tells it.
- Only 14 bits of the counter go. The receiver knows the other bits from the last frame.
- The nonce is the form and the whole counter of 64 bits. So the tag also protects bytes 0 and 1.
- The receiver takes each counter once. A frame can come up to 64 frames late.

#### The handshake

1. The remote sends Open. tally checks its tag.
2. tally sends Accept. The remote checks its tag.
3. Each side makes the two keys of the session, one for each direction. They are HMAC-SHA256 of the shared key and both fresh values.
   The fresh value of the remote has the version of the messages. So two versions never share a session.
4. The remote sends a Hello with the new key. tally uses the new session only from then on.

| When | Added frames |
|---|---|
| The first contact on the cable | 4: Open, Pair, Open, Accept |
| The program on the remote starts | 2: Open, Accept |
| Deep sleep and wake, or 3 s with no frame | 2: Open, Accept |
| tally starts again | 2, and the first Hello or key press that gets no answer |

The remote starts a handshake when a message has no answer for 40 ms. The last session stays in use until the new one is complete.
So a lost frame of the handshake costs only time.
If tally still does not answer, the remote sends two of them. Then it waits until the session ends, and sends one with each message.

Each side ends a session that has no frame for some time: the remote after 2.5 s, tally after 3 s.

#### Why no nonce comes twice

A nonce must never come twice with the same key. The counter starts at 0 in each session, so the keys of each session must be new.

- **What tally sends:** the fresh value of tally is a random number of 128 bits. So the keys are new, whatever the remote does.
- **What the remote sends:** the fresh value of the remote has the count of its starts and the count of its sessions since the start.
  The remote writes the new count of the starts to flash before it uses the key. It counts a session before it uses the keys of the session.
  So the value never comes twice for one shared key. An old Accept does not fit it, and the remote drops that Accept.
- This needs no random number, and no clock. The remote also adds 56 random bits, for the case that somebody restores an old copy of its flash.
- Each new contact gets a new shared key. tally sends the same key again only while no session had it, because a Pair can get lost.
- Deep sleep keeps the RAM, and with it the count of the sessions.
- The flash gets one write for each start of the program, and one for each new key.

#### Why these tags

Each frame has a tag of 8 bytes. A guess is right one time in 2^64, so no limit of the guesses is necessary.
A short tag for parts saves frames, but it needs such a limit. Then a person nearby can use the limit to block the pages.

#### What it costs

Measured with `tally sim` and the program in `qemu-arm`, for the first page of the AV deck:

| | Before | After |
|---|---|---|
| Frames to tally, for the first page | 97 | 117 |
| Frames to the remote, for the first page | 308 | 430 |
| All bytes, for the first page | 8740 | 12674 |
| A press of a hard key and its answer | 2 frames, 15 bytes | 2 frames, 37 bytes |

- Before, a full part had 27 bytes with its header, and did not fit in a frame of the radio.
- The time of this program on the remote is not measured yet. At 12 µs for a frame, the first page needs about 7 ms.
- The remote keeps shapes, so only the first page of a start needs this many frames.

### The screen is a player

**tally decides everything that the screen shows. The program on the remote is a player that knows no source and no page.**
So a new design, a new key or a new page needs no new program on the remote.

The remote keeps these things, and tally names them by an id:

| Thing | What it is | Its size |
|---|---|---|
| Shape | The outline of one filled area: an icon, a letter, the border of a key | 16 to 800 bytes, about 110 on average |
| Face | A list of shapes, each with a place and a colour | About 60 bytes (an estimate) |
| Book | The pages, the table of the hard keys, and the flag `Stay`, which keeps the display on | 13 to 41 bytes |
| Page | A list of faces, each with a place, a scroll range, and an id for a touch. The times of a hold, a blink and a lap, and the place to scroll to | Some bytes for each face |

- tally makes the shapes from its own SVG (`look/render/raster/vector.go`). The remote gets no SVG and no font.
- The id of a shape comes from its bytes. The remote asks only for a shape that it does not have. Thus each letter goes over the radio once.
- The remote draws a face one time, and keeps the picture. A scroll or a swipe only copies pictures.
- **The remote does the movement by itself**, because the radio is too slow for each picture: the scroll, the swipe, the ring of a hold, the ring that goes round, a blink.
  tally sends only which of these an item has.
- A finger gets its answer on the remote at once: the line round the key, and the vibration. tally then gets the id of the touch, and decides what it does.
- A new program is necessary only for a new sort of movement or touch.

**Each surface has its own design.** The deck and the remote have other sizes and other shapes, so each has its own pages and its own place in them.
They share only the state of the devices.

#### Measured on the remote

These are 41 faces of the prototype, 120 × 120, drawn 20 times each with `remote/src/bench.zig`.

| What | Result |
|---|---|
| Draw one face from its shapes | 4.2 ms on average, 5.6 ms at worst |
| All 41 faces | 61 different shapes, 6.5 KB in all, 3.4 KB if compressed |
| The same faces as images | 195 KB with the simple compression of the prototype |

- The drawing uses integers only. The pictures are the same as those of tally, except for small differences at the edges.
- The largest cost was the lines. The stroker of tally makes thousands of small parts that lie over each other: 11 KB for one ring.
  `strokeOutline` in `vector.go` makes one outline with few points. tally's own drawing can use it later, with new golden images.
- Gradients, clips and pictures are not in the format. A face that needs one must go as an image.

#### Other formats

A study of TinyVG, IconVG, HVIF, Flutter, Pebble and others found no format that fits.
TinyVG is near, but its Zig reader uses floating point, and we found no writer in Go. So this format is our own, and it is small.
The idea of shapes that stay on the device comes from the glyph sets of X Render.

### Speeds

| What | Speed | Source |
|---|---|---|
| Cable, one small message and its answer | 1.0 ms in the middle, 1.6 ms at worst, 200 tries | Measured |
| Touch reports | One each 12.6 ms | Measured |
| Radio, Hub to an Elite, the fastest pace with no loss | 263 messages a second | Harmony-NG, `rf_ota.c` |
| Radio, Hub to an Ultimate, in transfer mode | One each 4 ms | Harmony-NG, section 4.2 |
| Radio, large bursts to an Elite | 72 to 91 KB a second | Harmony-NG, `rf_ota.c` |
| Radio, a lost key press comes again | After 45 ms | Harmony-NG |

- No source gives the speed from the remote to the Hub. The delay of one small message on the radio is not measured. 5 to 10 ms is an estimate.
- In the normal mode of the radio, the remote gets a frame only with the answer to a frame that it sends.
  So tally cannot send at any time: the remote must ask often while its display is on.
- A frame from the dongle has the sub-ID `0x13`. A frame from a Hub has `0x12`. The remote must accept both.

## The engine with two screens

One engine has the deck and the remotes. The one-loop rule of [`architecture.md`](architecture.md) stays.

| Each screen has its own | All screens share |
|---|---|
| Page, place in the controls, open app | Sources, actions, modules and lanes |
| Gestures and holds | The state, the running count and the failure of each key |
| Sleep | The live source |
| The rate of the navigation steps | The work queue |

- A newer press stops the older composite action, on any screen, because the devices are shared.
- A press on the remote does not wake the deck, and does not change its page.
- The work queue belongs to the shared devices. So each screen can show the tasks of a press, whichever screen it came from.
- A failure marks the pressed key on all screens. The work queue shows which task failed.
- While the press of a source runs, no other source becomes live. For example, the Denon comes on with its last input.
  A source that was live before the press stays so until it loses it. The end of the press shows the true state.
- The dials, the big views, the configuration mode and the brightness stay on the deck.
- A double tap works only on the deck.

## Install and recover

These steps worked on one Harmony Ultimate One. **They can break a remote.** Use a remote that you can lose.

The tools and the kernel come from the release [v4.1.3](https://github.com/Harmony-NG/harmony-ng/releases/tag/v4.1.3) of Harmony-NG (commit `ff610c344`).
Its file `harmony-remote-v4.1.3.tar.gz` has the kernel, `6.18.65-harmony`. The Harmony-NG interface is not installed.

### Rules

- **Never write the bootloader.** The remote may then not start at all.
- Do not install U-Boot-NG. Its authors did not test it on this hardware.
- Do not change the kernel or `/kernel6/init` of Harmony-NG. The reset with Menu + Off also needs that script.
- Keep SSH independent of this program. It must start first, so that a bad program cannot lock you out.
- Keep the remote on USB, with a cable that also gives power, for each write to flash.
- Stop if a backup is not complete.

### Stages

1. Install the last firmware of Logitech, 4.15.330, with `tools/harmony_firmware.py`. The remote restarts and installs it by itself.
2. Open SSH with `tools/setup_remote.py`. The remote then shows as a USB network adapter with the address `192.168.2.1`.
   The computer needs the address `192.168.2.2` on that adapter.
   The SSH server is old: use a separate Ed25519 key, because it has no post-quantum algorithms.
3. Make a backup of the files, with `tools/setup_remote.py --backup`.
4. Make a backup of the flash: the bootloader, both kernels, the root system and the factory data. Read each one two times, and compare.
5. Install the kernel with `tools/install_remote_kernel6.py --backup`. It also makes its own full backup, about 126 MB.
   It puts the stock kernel in the second kernel volume, writes Linux 6.18, restarts the remote, and confirms the new system.

After stage 2, the screen can stay on the Harmony logo. That is not a fault.

### The way back

| Problem | What to do |
|---|---|
| The program ends or hangs | The starter starts it again. If you started it from RAM, restart the remote |
| Linux runs, but the screen does not react | Hold Off for about 8 s |
| The new kernel does not answer after the install | The next restart starts the stock kernel. No action |
| A cut write of the kernel | The bootloader starts the second kernel. Run the install again |
| You want the stock system | `tools/rollback_remote_kernel6.py --backup DIR`, or `--kernel2` |
| You want the stock state, with no settings and no SSH | Hold Menu + Off for about 20 s |
| `/kernel6/init` is damaged | Open the remote, and use its serial connection. We did not test this |
| A hang in deep sleep | You may have to disconnect the battery. We did not see this |

**Do not hold Menu and Off together in normal use.** That is the reset.

### The start from flash

The start script of Harmony-NG, `rcS`, loads the drivers and starts SSH. Then it runs `/data/init.sh`. Our `init.sh` runs the starter.
**SSH thus starts first, and does not need any file of tally.**

| File on the remote | What it is |
|---|---|
| `/data/init.sh` | Runs the starter. If the starter ends, BusyBox feeds the watchdog, so SSH stays |
| `/data/tally/start` | The starter, `remote/src/start.zig`. An update of the program does not change it |
| `/data/tally/a`, `/data/tally/b` | Two slots. Each has a version of the program, and its checksum |
| `/data/tally/state` | Which slot is good, which one is on trial, and the count of the tries |
| `/data/tally/failure` | The last failure. Each start of the remote writes it 8 times at most |
| `/data/tally/init.sh.before` | The `init.sh` from before the first install |
| `/tmp/tally/log`, `log.1` | The log, in RAM, 256 KB each. A restart removes it |

#### The rules

- A new version goes in the slot that is not good. It is then on trial.
- It becomes good after 60 s, if the screen showed a picture and the touch chip answered. It does not need tally for that.
- After three ends in less than 60 s, the good version starts. After 60 s with no picture or no answer of the touch chip, there is no other try.
- The count of the tries goes to flash before each start. So a version that hangs the whole remote also has three tries.
- After five short runs of the good version, the starter rests: the display is off, and SSH works. The next start of the remote tries again.
- With no other version, a version on trial is never dropped. After three ends, or five restarts of the remote before the minute is over, the starter rests.
- The starter checks the checksum of a version before each start. If the good version is damaged, the other one starts.
- The starter writes to flash only when the remote or a trial starts, and when a version becomes good or fails.
- It does not use the date.

#### A power cut

The starter writes each file under a new name, waits until it is on the flash, and then renames it.
So a power cut leaves the old file or the new one. The state names a new version only after all its files are there.
A test cuts the power at each of these steps.

#### The watchdog

- The hardware watchdog restarts the remote 60 s after the last feed. The driver cannot stop it, and cannot change the time.
- The program gives a sign of life each second. After 20 s with none, the starter ends the program and starts it again.
- If the kernel does not let the program end, the starter stops the feeds, and the watchdog restarts the remote.
- In deep sleep the clock of the watchdog stops with the processor. Measured: with the watchdog on, this remote slept 263 s and did not restart.
  So the starter does nothing special. A hang on the way in or out of deep sleep, with the clock on, also ends in a restart.

#### At rest

- On USB power, the remote stays on for SSH.
- On battery, it goes to deep sleep after 10 minutes. A key ends the sleep, and the starter then tries the version one more time.
- A movement or the hourly alarm also ends the sleep, but only for some seconds.
- A cable with too little power counts as battery. The remote then also goes to deep sleep. Press a key, and SSH works again for 10 minutes.
- If the starter itself is damaged, there is no deep sleep, and the battery empties in one or two days (an estimate).

#### Measured on the remote

The starter ran from RAM, with other folders and a plain file in place of the watchdog:

- A new version loaded, was on trial, and became good after 60 s.
- The starter found a frozen program after 20 s, and started it again.
- A broken new version was gone after 4 s, and the good one ran again.
- The starter refused a wrong checksum.
- The dry run of the installer works over SSH.

#### Install

Connect the remote with a cable that also gives power. The remote must have the kernel of the stages above.

1. Read what the install would do: `./run harmony install --dry-run`. This writes nothing.
2. Install: `./run harmony install`.
3. Restart the remote and wait for the result: `./run harmony restart`.
   It succeeds only if this version ran for a minute. If not, it says what runs, and the last failure.
4. At any time, read the state: `./run harmony status`.

- The first install keeps the old `init.sh` on the remote and in `~/.local/state/tally/harmony`. Keep that file for `uninstall`.
- The last step of the install removes `/mnt/data/kernel6/ui-upgrade-pending`. Before that step, the remote starts nothing of tally.
- The install stops if a checksum or a backup is wrong. Run it again after you find the cause.
- For a new version, do step 2 again. It starts at once, with no restart.
- The starter stays as it is. To replace it too, add `--starter`. It then works from the next restart.
- The tool uses the SSH key `~/.ssh/harmony_owner_ed25519` if it is there. For another key, add `--key FILE`.
- The SSH server of the remote has no post-quantum key exchange. The tool allows the older one for this connection only.
- To install the programs of a release, rename them to `tally-remote` and `tally-start`, and give their folder with `--files`.

#### Go back

- `./run harmony rollback` starts the other version. If a version is on trial, the good one starts.
- `./run harmony uninstall` puts the old `init.sh` back, and removes `/data/tally`. The remote then starts nothing by itself, as before the install.

#### When the remote does not come back

1. Wait two minutes. A version that fails has three tries.
2. Try SSH: `ssh root@192.168.2.1`. If it answers, read `./run harmony status` and `/tmp/tally/log`. Then roll back or install another version.
3. If SSH does not answer, make sure that the cable carries data and power.
4. Hold Off for about 8 s. The remote restarts, and SSH works before the program starts.
5. To stop all starts of tally, run this on the remote in that time: `touch /mnt/data/kernel6/ui-upgrade-pending; sync; reboot`.

## Build, test and run

```sh
mise install
./run remote               # the unit tests, the build for the remote, and the simulated cases
./run remote dist/screens  # the same, and keep the last screen of each case as a PNG in remote/dist/screens
```

- The binaries are `tally-remote` and its starter `tally-start`, in `remote/zig-out/bin`. They are static and need no libc. They run on Linux 2.6.37 and 6.18.
- `go run ./remote/tools/assets remote/src/assets/look.bin remote/tools/faces.txt` makes the shapes of the remote's own screens and the faces of its tests again.
- The simulated cases run that binary in `qemu-arm`, with files in place of the devices. They need `qemu-arm` or Nix.
- They do not simulate the screen driver, the touch chip, the radio or the battery. Test these on the remote.

To run it from RAM, for a test on a remote where the start from flash is not installed:

```sh
ssh root@192.168.2.1 'cat > /tmp/tally-remote && chmod 755 /tmp/tally-remote' < remote/zig-out/bin/tally-remote
ssh root@192.168.2.1 '(setsid /tmp/tally-remote </dev/null >/tmp/remote.log 2>&1 &)'
```

To test the pages with no play-room device, run the simulator:

```sh
go run . sim --config examples/avdeck/layout.json --no-deck
```

With `--mouse`, the trackpad, the keyboard and the gamepad work on this computer.
Your user then needs write access to `/dev/uinput`. See [`simulator.md`](simulator.md).

The program for the remote also runs in `qemu-arm` with the simulator:

1. Copy `examples/avdeck/layout.json` to `sofa.json`. In the copy, add `"listen": "127.0.0.1:5579"` and `"remote": "127.0.0.1:5580"` to the surface `sofa`.
2. Start the simulator: `go run . sim --config sofa.json --no-deck --speed 10`.
3. Run `python3 remote/tools/emulate.py QEMU OUT_DIR sim --peer 127.0.0.1:5579`. It walks through the pages, and saves the screens as PNG files.

## Order of work

1. Move the program into this repository, with its build and CI. Done.
2. Agree on the pages and the look, with a prototype on the remote. The prototype exists.
3. Write the messages, with the shared examples for Go and Zig. Done.
4. Connect the remote to `tally sim` over the cable. The code exists. Test it on the remote.
5. Add the tasks and the hints. Done: the page Progress.
6. Measure the battery for a night. Then install the start from flash. The code of the start exists.
7. Encrypt the messages, and pair the remote over the cable. Done. Test it on the remote.
8. Add the radio when the dongle is here. Measure its delay before the design of the trackpad is final.
