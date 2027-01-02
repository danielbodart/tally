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
- `tally sim` shows the pages of the AV deck on the real remote, and controls a simulated room. **It switches no real device.**
- Without tally, a scroll and a swipe still work. Only a tap is refused.
- The messages are encrypted, on the cable too. See [The secure link](#the-secure-link).
- The IR signals that tally names for a hard key. The remote sends them when tally does not answer.
- The display and the key lights go off after 30 s. A key wakes them and also works. A touch only wakes them.
- While a press that began on the remote runs, the display stays on. The 30 s start again at the end of the press.
  This stops when tally is silent for 3 s, and 10 minutes after the last key or touch. A press on the deck has no effect on it.
- Deep sleep on battery. A key or a lift of the remote ends it.
- A lift also switches the display on, on battery and on USB. In the first 2 s after the display goes off, it does not.
- An info screen: battery, memory, storage, Linux, radio version, speed and tilt. Hold Info for 0.5 s to open it.
- A trackpad that moves the pointer of a computer over the USB network, and a keyboard. The PC source has a key for each of them.
- A gamepad: a stick on the screen, the tilt as the other stick, and the keys as the buttons. See [The gamepad](#the-gamepad).
- Vibration for a tap and a hold, and for a press that failed.
- The "find me" alert, in the simulation. See [Find the remote](#find-the-remote).

The remote can start the program by itself, with a fallback to the last good version. See [The start from flash](#the-start-from-flash).
tally gives the remote a new version of the program. See [Updates over the link](#updates-over-the-link).
The start from flash is installed on this remote, and one restart tested it. An update over the link worked there from RAM only.

### What is only planned

- The remote on the real play room. The daemon starts it only with `--surfaces`.
  For the trackpad, the keyboard and the gamepad, it also needs `--virtual-inputs`. See [The virtual inputs](#the-virtual-inputs).
- The radio. The code exists, and works with a simulated radio. No message went over the air yet. See [The radio](#the-radio).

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
| Touch | Synaptics TM2176, 0 to 782 across and 0 to 1009 down, 79 reports a second, two fingers at most, as its own register tells | Measured |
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
Only [`touch.zig`](../remote/src/touch.zig) reads the fingers. It gives a list of no, one or two fingers to the pages, the trackpad and the gamepad.
So a new app with keys gets two fingers without more work.

- The events of the driver start the reading. While a finger is down, the program also reads the chip each 14 ms.
- A finger keeps its place in the list until it lifts.
- A finger that wakes the display does nothing until it lifts. The other finger works.
- If the chip does not answer, the first finger still works, with the data of the driver.
- The driver gives Star and Home for the first finger. The program finds them for the second one.

On a page with keys:

- Each finger presses its own key. If two thumbs overlap, the key that was pressed first goes first. A key with a hold waits for its own lift.
- During a scroll or a swipe, another finger does nothing.
- A finger that stays still for 2 s only holds the remote. It presses no key, and the other finger works.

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
- The driver of Linux 6.18 can miss the lift of a finger. After 2 s with no report and no finger on the chip, the program resets the driver through `inhibited`.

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
- The power driver of Harmony-NG can lose the signal of the power chip, for example after a cable with a bad contact.
  The driver then keeps the last source. On 2026-12-31 it said "usb" for 6.5 hours without a cable, and the remote did not sleep.
  Linux also did not check for an empty battery. The program now asks the chip each second, and corrects the driver after 7 s.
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
   If not, the group goes on the same page, also in the row of the last key. The page Progress is an exception, because it comes and goes. A key that shows in part at the bottom tells that there is more.
5. **The skip keys have two functions.** A short press is Previous or Next. A hold is Rewind or Forward.
6. **The first page has the keys of the deck**, two across. The order is row 1 and then row 2 of the deck, from left to right.
7. **A small black gap** of 4 pixels is between two keys, as on the deck. Each key is thus 116 × 116.
   A key that is alone in the last row of its page takes the whole row: 236 × 116. The icon and the words keep their size.
8. **The look is the look of the deck**: the same faces, colours, states and fonts.
9. **A page that is too tall scrolls up and down.** The key of the live source always shows in full when the first page comes on the screen.
   The page scrolls for it only if it must, and never while a person looks at it. An app does not change the scroll of the pages. The order of the keys never changes.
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
| `radio` | `"auto"`: the first dongle in a USB port. Or the device node of a dongle, such as `/dev/hidraw3`. The default is no radio. The cable is always the first choice. |
| `home` | The ids of the keys of the first page, in order. The default is the first page of the deck. |
| `hard` | An object from a hard key to its functions, for all sources. |
| `items` | Items that the page of each source in `sources` gets, after its own. |
| `sources.<id>` | A source of the strip: `navigation`, `hard` and `items`. `{}` is a page with only the items of the surface. |
| `progress` | `open` (the default): the page Progress opens by itself. `page`: it is only there. |
| `update` | `true` (the default): tally gives the remote the program of its release. `false`: it does not. See [Updates over the link](#updates-over-the-link). |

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
- The keyboard has four pages: letters, numbers, signs, and a QWERTY keyboard as on a phone. A swipe goes from one to the next, and from the last to the first.
- Hold the remote sideways for the QWERTY keyboard, with its top to the left, as for the gamepad. `?123` shows numbers and signs, and `abc` shows the letters again.
- While the QWERTY keyboard shows, the arrow keys work as you see them. On the other pages they work as usual.
- The computer must have the UK keyboard layout.
- An app also closes when its source is not live any more, and when the remote is silent for 3 s. It then releases all buttons.
- The volume keys work while an app is open. Power also works, but not in the gamepad.

### The virtual inputs

The flag `--virtual-inputs` makes a mouse, a keyboard and a gamepad on the computer that runs tally (Linux).
The daemon and `tally sim` both have it. Without it, the apps do not open in the daemon, and `tally sim` only writes the log.

- The user of tally needs write access to `/dev/uinput`.
- The mouse and the keyboard come with the first app that needs them, and stay until tally stops.
- The gamepad is there only while its app is open.
- Another program on the same computer can read them as real devices. For example, Moonlight sends them to the computer that it is connected to. Nobody tested that yet.

### The gamepad

Hold the remote sideways in two hands, with its top to the left. The screen is then under the left thumb. The arrows and the colour keys are at the right.
The computer sees an Xbox style gamepad. The app is `hid.gamepad`.

| Part of the remote | Gamepad |
|---|---|
| Large pad on the screen | Left stick, analogue. Its end is the circle of points. |
| Tilt | Right stick, inverted: the right hand down is left, and the upper edge away from you is down |
| Blue, Yellow, Green, Red, or the letters on the screen | X, Y, A, B: the same colours as on an Xbox gamepad |
| OK | A |
| Arrows, as you see them | Hat: Up is left, Down is right, Left is down, Right is up |
| Menu | Menu (Start) |
| Info | View (Select) |
| Home | The button with the logo |
| Forward, Stop: the upper edge, at the left | Left trigger, left bumper |
| Guide, DVR: next to the colour keys | Right trigger, right bumper |
| A tap on "Tap centre", next to B | The position of now is the centre of the tilt |
| Volume, Mute | As before |
| Back, Exit | Close the gamepad |
| Power | Nothing |

- Power does nothing, because one short press switches the room off. Press Exit and then Power.
- The position at the start is the centre.
- The dead zone is 3 degrees, and the stick is at its end at 35 degrees. These numbers, the curve and the signs of the directions are at the top of `internal/modules/hid/gamepad.go`.
- Two arrows work together if two fingers press them. One thumb between two arrows presses only one of them.
- The bar under the pad shows the right stick across, and the bar at its right shows it up and down, as the computer has them. tally sends them back after each Tilt. A letter lights while its key is down.
- A finger can go past the circle, up to the edge of the square. One short pulse tells that it goes past the circle, and two tell that it is at the edge.
- Outside the square, the stick goes to its centre until the finger comes back.
- The program does not read the motion sensor during a pulse, because the sensor feels it.
- The remote has no gyroscope. It feels how far it leans, but not a turn round a vertical line.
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
- In deep sleep the remote has no link. The press then fails at once with "no link: the remote sleeps, is off or is out of reach".
- If the remote starts again during the alert, the press fails with "the remote started again".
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
The pad has the whole screen. Exit and Back close it.
A thin line shows the right and the lower edge, which scroll. Each edge is 28 px wide for a finger.

The gestures of the trackpad:

| Touch | Result |
|---|---|
| Slide | The pointer moves. A slow finger moves it less, to aim |
| Tap, double tap | Left click, double click |
| Hold still for 0.5 s, or a tap with two fingers | Right click |
| Slide along the right or the lower edge | Scroll up and down, or across. The page follows the finger. |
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
   While the page of the trackpad or the gamepad shows, the remote also sends the state each second. So a short loss leaves no button down.
   If tally gets no state for 3 s, it releases all the buttons and keys.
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
| Remote to tally | Tilt | The state of the gamepad: the keys that are down, the place of the finger, and the tilt |
| tally to remote | Root | The newest book |
| tally to remote | Part | A part of a block, with the number of the load |
| tally to remote | Ack | The last event that tally has |
| tally to remote | Feedback | A vibration, or the start or the end of the "find me" alert |
| tally to remote | Sticks | What the gamepad shows: both sticks, and the button that is down |

tally drops an event that is older than 500 ms, or 1.5 s if the surface has a radio. The remote tells the age of the event.
A Hello, an Event, a Pointer and a Tilt also have the clock of the remote, in ms. So tally sees by its own clock that a frame was long on its way.
A Pointer or a Tilt that is too late moves nothing and clicks nothing. A late Pointer is only the start for the next difference.
A Tilt has 15 bytes, and 25 bytes with the encryption. The remote sends it at once for a key, a new finger or a lift. For a movement, 20 ms or more are between two messages.
A firewall drops the frames that the remote starts. So tally calls the remote each second.

### The secure link

`internal/player/secure` in Go and `remote/src/secure.zig` in Zig encrypt each frame. They sit between the session and the carrier.
Both read `internal/player/secure/testdata` in their tests.

#### What it protects

Somebody near the radio can receive each frame, and can send frames. That person cannot do these things:

- Read a message, for example a key of the keyboard page.
- Make a message, for example a key press or a page.
- Send an old message again. This is also true after a restart of tally or of the remote.
- Read a recording later, with a stolen key. Each session has its own keys, and both sides erase them at its end.
  This matters because of the keyboard: a person can type a password with it.

#### What it does not protect

- **Jamming.** The remote then shows "No connection", and a hard key sends its IR signal. The pages still scroll and turn, and a tap is refused.
- **The remote itself.** A person who opens it, or who has SSH, can read its key.
- **The cable.** It gives a new key to the remote, and the key is not encrypted there.
  Any computer on the cable that acts as tally can give the remote its own key, and then control it.
- **A stolen key.** It gives full control of the remote. See [Who can send a program](#who-can-send-a-program).
- **The time and the length of each frame.** They tell when a person uses the remote, and if it is a press or a pointer. They also show the rhythm of typing.
- **A theft during a session.** Its keys are then still in the memory of the remote. In Go, a copy can stay in the memory of a library for longer.
- **A quantum computer in the future.** With a recording and the stolen key, it could break X25519.
- **A short delay.** A person who blocks a frame can send it later, once. This needs a radio that blocks and receives at the same time.
  tally drops an event that is older than 500 ms, or 1.5 s if the surface has a radio. It ends a session after 3 s of silence.
  If the person holds all frames from the start of a session, tally cannot see that part of the delay.
  But a new session must start in 1 s. So with a radio, a press never acts after more than 2.5 s.
  The remote waits 3 s for the answer to a press. Only then do its next keys go as IR. It never sends the same press both ways.

#### What an attacker on the air can still do

- Block the radio while the attacker is near. The hard keys then use IR.
- Take frames out of the air, so that the pages load slowly.
- See when a person uses the remote, and roughly how.
- Delay a key press by a short time, once.
- Disturb a pairing while it runs.

An attacker cannot read, make or repeat a message, and cannot get the key.

#### The key

- Each remote shares one random key of 256 bits with tally. tally makes it.
- tally gives the key over the cable, at the first contact. There is no step for a person, and no PIN.
- A remote with a key of another tally also gets a new key over the cable. Both logs tell this.
- tally gives a new key at most once a minute, because each one is a write to flash. The key is for one address, and only for 10 s.
- tally takes a frame of the cable only from the network adapter that has the `listen` address. Only Linux can check this.
- If `listen` is `0.0.0.0`, tally takes frames from each adapter. Do not use it for a real remote.
- **A radio never gives a key.** A remote with no key, or with another key, has no link over a radio.
  Each frame keeps its way (`secure.Frame.Cable`). A Pair goes back only on the cable that brought the Open.
  If the cable goes in the middle, the radio does not end the pairing. Connect the cable again.
- There is no message without encryption. A program that does not encrypt gets no answer, and tally writes one line in the log.
- tally keeps the key in `$XDG_STATE_HOME/tally/remote-<surface>.key`. Only the user can read it.
- The remote keeps the key in `/mnt/data/tally-remote.key`. The last argument of the program gives another path. The argument before it is the device of the radio.
- If the remote cannot write this file, it has no link. The screen shows "Cannot save the key".
- To give a new key, delete the file on the remote, connect the cable, and start the program again.

#### The frames

The cipher is Ascon-AEAD128 (NIST SP 800-232). It is the fastest one on this processor that we measured: 11 to 12 µs for a frame.

| Frame | Byte 0 | Then | Tag |
|---|---|---|---|
| Message | `10` and 6 bits of the counter | 8 bits of the counter, then the encrypted message: 3 to 15 bytes | 8 bytes |
| Part | `11` and 6 bits of the counter | 8 bits of the counter, then the encrypted part: 4 to 15 bytes | 8 bytes |
| Open, from the remote, 3 frames | `0x28` to `0x2a` | The first byte of the message, then 17, 17 and 15 bytes of it | In the message |
| Accept, from tally, 2 frames | `0x2b` and `0x2c` | 24 bytes of the message | In the message |
| Pair, from tally, 2 frames, on the cable only | `0x2d` and `0x2e` | The first byte of the key, then 16 bytes of it | None |

- The type of a part does not go, because its form tells it.
- Only 14 bits of the counter go. The receiver knows the other bits from the last frame.
- The nonce is the form and the whole counter of 64 bits. So the tag also protects bytes 0 and 1.
- The receiver takes each counter once. A frame can come up to 64 frames late.

#### The handshake

It is `Noise_NNpsk0_25519_ChaChaPoly_SHA256` of the [Noise Protocol Framework](https://noiseprotocol.org/noise.html), with no change. ESPHome uses the same one.
So tally has no key exchange of its own design, and the code of other people can test ours.

| Part | Code |
|---|---|
| The handshake in Go | The library `github.com/flynn/noise` |
| The handshake in Zig | `remote/src/noise.zig`, on top of `std.crypto` |
| The same for the simulated cases | `remote/tools/secure.py`, for tests only |
| The cut into frames | `internal/player/secure/noise.go` |

All three read the public vectors of this handshake, `testdata/noise.txt`. Go and Zig also compare a whole session, `testdata/frames.txt`.

1. The remote makes a new X25519 key pair, and sends Open. The Noise message has 49 bytes: the public key, and the encrypted version of the messages.
   With another version, only the messages of [an update](#updates-over-the-link) go.
2. tally checks the shared key. Then it makes its own key pair and sends Accept, 48 bytes.
3. Each side calculates two keys of 32 bytes, one for each direction. Ascon uses the first 16 bytes.
4. The remote sends a Hello with the new key. tally uses the new session only from then on.

| When | Added frames |
|---|---|
| The first contact on the cable | 10: Open, Pair, Open, Accept |
| The program on the remote starts | 5: Open, Accept |
| The display wakes, or 3 s with no frame | 5: Open, Accept |
| tally starts again | 5, and the first messages that get no answer |
| A session of one hour | 5, in the background |

- The remote starts a handshake when a message has no answer for 200 ms. The last session stays in use until the new one is complete.
- The same Open goes again after 80 ms with no answer. tally gives the same Accept for it. So a lost frame costs only time.
- If tally does not answer in a session, the remote sends two of them. Then it waits until the session ends, and sends more with its messages.
- Each side ends a session that has no frame for some time: the remote after 2.5 s, tally after 3 s. Then it erases the keys.
- tally does not answer an Open whose session was in use, and it keeps the last 8 sessions that wait for a first frame.
  So nobody can push a session away with one old Open.
- The remote tries at most two wrong Accepts for each Open that it sends, because each one costs 25 ms.

#### The time and the random numbers

| On the remote | Time | |
|---|---|---|
| Make a key pair and the Open | 25 ms | Measured |
| Check the Accept and make the keys | 25 ms | Measured |
| The 5 frames over the radio | 20 ms | Calculated from 4 ms for each frame |

- The remote makes the next key pair after 1 s without use. So a wake waits only for the second line.
- The remote has no hardware for random numbers, and keeps no seed. The kernel collects them from the times of its interrupts.
- The program needs `getrandom`, so Linux 3.17 or later. On the stock kernel it has no link.
- `getrandom` gives none until the kernel has enough of them. Then the remote has no link, and tries again. This can occur soon after a restart. In the one restart that we tested, they were ready before the program started.
- After deep sleep, the kernel mixes new values in. A sample of 24 MB had no pattern.

#### Why no nonce comes twice

A nonce must never come twice with the same key. The counter starts at 0 in each session, so the keys of each session must be new.

- Both sides put a new random X25519 key in each session. One of them is enough to make the keys new. To protect old recordings, both must be random.
- tally makes a new key pair for each Open that it has no open session for. The remote uses its key pair for one session only.
- So neither side must count its starts, and a start writes nothing to flash. Only a pairing writes the flash.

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

#### Considered and not chosen

- Our own exchange from HMAC-SHA256, which the first versions had. A stolen key opened old recordings.
- X25519 mixed into that exchange. We would join the standard parts by ourselves, and that is where faults are likely.
- Noise with Ascon as its cipher. We found nobody who published it, so no other code can test ours.
- EDHOC (RFC 9528). It needs more message formats, and its exchange has 101 bytes or more.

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

- No source gives the speed from the remote to the Hub, or the delay of one small message.

## The radio

The code is in `driver/harmonyrf` (the dongle), `internal/radio` (the carrier and `tally radio`) and `remote/src/radio.zig`.

### What the sources say

**Most facts of this part come from the sources.** [Measured on the remote](#measured-with-the-dongle) has the numbers of the real radio.

| Short name | Source |
|---|---|
| D | The firmware of the dongle of Harmony-NG, commit `6691f8a` |
| N | harmony-ng, commit `eb834443c` |
| P | `docs/HARMONY_RF_PROTOCOL.md` in N, with its section |

#### The computer and the dongle

- The dongle is a USB HID device, `cafe:4012`, not a serial port. The program reads and writes `/dev/hidrawN` (D `src/usb_descriptors.c:20-100`).
  The serial port is a console for text commands. A second serial port takes the large frames of a newer radio.
- The first byte of a report is its id. The sizes are 7 bytes (`10`), 20 (`11`), 30 (`12`) and 32 (`20`). USB takes one report each millisecond.
- `10 FF 80 00 00 01 00` starts the dongle, and `10 FF 81 F1 01` asks for the version of the radio. The answer is always 39 (D `src/rf_proto.c:456-469`).
  Only the console command `v` gives the version of the firmware (D `src/main.c:401`).
- `10 FF 83 B5 <row>` reads the table of the remotes (D `src/rf_proto.c:378-423`).
- `12 <place> <28 bytes>` puts a frame in the queue of a remote. The queue has room for 31 frames. A full queue gives an error (D `src/rf_proto.c:425-443`).
- `20 <place> 42 00 <count>` tells that the remote fetched frames (D `src/rf_proto.c:67-79`). **No command empties the queue.** So tally keeps at most 8 frames in it.

#### Pairing

- The computer opens the dongle for some seconds with `10 FF 80 B2 01 00 <seconds>`. The dongle uses the first free place of 6 (D `src/rf_proto.c:99-127`, `206-240`).
- The remote looks for it with `10 FF 80 B2 01 01 00`, once a second (N `payload/source/remote/remote_rf.c`, `rf_pairing_worker`).
- The dongle keeps its own address, and the address, type and name of the remote. The radio chip of the remote keeps the address of the Hub (P 7.3).
- **A remote knows one Hub.** The chip refuses a new pairing until the program clears the old one (N `remote_rf.c`, `cc2544_clear_once`).
- Another radio can answer first while the pairing runs. It gets no key, so it only stops the connection. Then run `tally radio --replace`. Wait a minute between two tries.

#### Who can send

- The remote can send at any time. **The dongle can only send in the answer to a frame of the remote**: one frame for each frame (D `src/esb_prx.c:414-460`).
  tally cannot be fast enough for the same answer. So the answer to a frame comes with the next one.
- In the normal mode (`20 20`), the remote gets a frame only when its program sends one (P 4.2).
- In the transfer mode (`20 30`), the radio of the remote asks by itself, about each 4 ms on an Ultimate (P 4.2). P 7.6 still lists this mode as not checked in detail.
- The radio sends a lost frame again after 1.2 ms (P 7.4). The dongle drops the copies (D `src/esb_prx.c:644-655`). **The sources do not tell how often it tries.**
- After 1.5 s of silence, the dongle looks for the remote on 24 channels, 40 ms on each (D `src/esb_prx.c:58-62`, `659-674`).
  **The sources do not tell how long the two need to find each other.**

#### Our frames

- A frame has 28 bytes: a header, a type, flags and 25 bytes (P 3.1, 3.2). It always has this size, so it does not tell the length of a message.
- The types of Logitech and Harmony-NG are `0x0a` to `0x4e` (P 5.1). Only while the pairing is open does the dongle read the types.
- Our header is `0x50` with 4 bits of our own: the frame has its length in the last byte, or is of `tally radio`. Logitech has a counter in these bits.
  The sources do not tell if the chip of the remote reads them. `internal/radio/frame.go` is the one place to change this.
- The radio does not encrypt these frames (P 7.5).

#### The device of the remote

- `/dev/rfspi` takes and gives one whole frame. A write waits up to 1 s, and gives 0 when it worked (N `build/kernel6*/drivers/harmony_cc2544.c`).
- The device has no `poll`. So two small processes sit between it and the program.
- Only one program can use it.
- The frame of the remote is `20 <mode and place> 12 <place>` and the 28 bytes. A frame from the dongle is `20 <place> 13 48` and the 28 bytes (D `src/rf_proto.c:425-443`).
- After a silence, the program sends the pulse `12 01 00 00 00 00 00 00 00 00`, and waits 5 ms (P 3.4).
- In deep sleep, the chip has no power. It keeps the pairing, but not the mode. tally cannot wake the remote.

### What the code does

- The display is on: the transfer mode, so that tally can send at any time. The display is off: the normal mode, and no frame.
  An [update](#updates-over-the-link) that loads also uses the transfer mode while the display is off.
- An answer takes longer than 40 ms: the remote asks each 15 ms with an empty frame. So the link also works if the transfer mode does not.
- tally drops a frame that waits longer than 500 ms for the remote. When somebody pulls the dongle out, tally tries again each 2 s.
- Each frame is encrypted. One key and one session are for the cable and the radio together.

#### The cable and the radio

- **The cable is the first choice.** A side uses only the cable while it is sure that the cable works.
- The remote is sure while a frame came over the cable in the last 2.5 s, no question waits longer than 40 ms, and the last answer came there.
- tally is sure while the newest frame of the remote came over the cable, in the last 2.5 s.
- Without that, a frame goes both ways. The receiver takes it once, because each frame has its own counter.
- So the session stays when somebody pulls the cable out or puts it in. A key press comes once.

#### When the radio is on

- **The radio of the remote is off until tally allows it.** tally calls the remote over the cable each second. The call is `1` if the surface has `radio`, and `0` if not.
- The remote keeps this in the file of the key with `.radio` at the end. So a start with no cable can use the radio.
- To stop the radio, remove `radio` from the config, and connect the cable once.
- The remote opens `/dev/rfspi` only with this permission and with a key. Without them, it sends nothing to the chip.
- With them, it asks the chip for its pairing. A chip without a pairing gets nothing more.
  Such a chip answers with an error, `10 ff 8f 83 b5 03`, not with zeros. Measured on the remote.
- Linux starts the chip before our program, also when no program opens the device (N `harmony_cc2544.c:761`). **The sources do not tell how much power that takes.**
- `tally radio` over the cable also starts the radio. This is not kept.
- These calls have no check of the sender. So the remote writes the permission to flash at most once a minute.
  It also clears the pairing of the chip at most once a minute. A change of the permission works at once, also before the write.

#### A wake

- The remote keeps the key of a wake for tally: 150 ms on the cable, and 1 s on the radio (`cable_wait_us` and `radio_wait_us` in `remote/src/link.zig`).
  Then it sends the key as IR, and never to tally.
- If the radio is paired, and the cable gives no answer in 40 ms, the time of the radio counts.
- tally takes an event of up to 500 ms on the cable, and 1.5 s with a radio (`MaxAge` and `RadioMaxAge` in `internal/player/link`).
- The remote waits longer for the answer: 600 ms on the cable, and 3 s if the surface has a radio (`cable_event_us` and `radio_event_us`).

#### The two bytes that are free

A frame of the radio has room for 27 bytes, and ours have at most 25. A part of 14 bytes in place of 12 needs 14% fewer frames for a page.
It also needs another version of the messages, and new examples for Go, Zig and Python. **First measure if the radio takes our header.** So this is not done.

### Simulated speeds

**These numbers come from a model of the radio, not from a radio** (`driver/harmonyrf/harmonyrftest`).
The model uses 4 ms for a frame and its answer, and up to 0.96 s to find each other. The loss is for each packet. The model does not send a lost frame again, except in the last column.

| What | Cable | No loss | 5% loss | 20% loss | 20% loss, 3 more tries |
|---|---|---|---|---|---|
| A key press to tally, in the middle | under 1 ms | 3 ms | 3 ms | 3 ms | 3 ms |
| The same, 95% of the presses | 1 ms | 5 ms | 5 to 15 ms | 62 ms | 6 ms |
| The first page of the AV deck, empty cache | 0.01 s | 1.7 s | 2.2 s | 4.1 s | 1.8 s |
| Pointer messages each second, of 79 touch reports | 76 | 76 | 72 | 62 | 76 |
| Key of a wake to tally, after 2 s of silence | - | 0.02 to 0.95 s | 0.01 to 0.94 s | 0.48 to 0.91 s | 0.01 to 0.92 s |
| Wakes that took more than 1 s, so the key went as IR | - | 2 of 20 | 1 of 20 | 1 of 6 | 1 of 20 |

- All frames are encrypted. Without encryption, the first page needed 1.2 s with no loss. The parts are smaller now.
- With a full cache, the page is there at once after a wake. Only the connection must come back.
- The two radios need up to 0.96 s in the model, and the handshake comes after it. So a few wakes still need more than 1 s.
  If the real radio is as slow, use 1.2 s for `radio_wait_us`. If it is faster, use less: then the IR signal comes sooner when tally is off.
- A lift of the remote wakes it before the press. Then the radios have more time.

### Measured with the dongle

An nRF52840 dongle with the firmware v0.2.1, a Harmony Ultimate One, and both on one desk. Three runs with no cable. All frames are encrypted.

| What | Measured | The design counts on |
|---|---|---|
| A question and its answer | 10 ms, 95% in 11 to 18 ms | |
| A frame to the remote | 3.4 to 3.6 ms, 0 of 1500 lost | 4 ms |
| A frame from the remote | about 3.2 ms, 0 of 1500 lost | 4 ms |
| The radios find each other after 2 s of silence | 15 to 17 ms in 12 of 15 tries, 660 to 673 ms in 3 | up to 960 ms |

- The chip of the remote takes our header, and the transfer mode works.
- More distance, a wall or a cupboard, and the power that the radio takes are not measured yet.

### The first hour with the dongle

1. Install the firmware of Harmony-NG on the dongle. [Its README](../third_party/harmony-ng-rf-dongle/README.md) has the steps.
2. Give your user access to the dongle. Put this rule in `/etc/udev/rules.d/70-harmony-rf.rules`, and connect the dongle again:

   ```
   SUBSYSTEM=="hidraw", ATTRS{idVendor}=="cafe", ATTRS{idProduct}=="4012", TAG+="uaccess"
   SUBSYSTEM=="tty", ATTRS{idVendor}=="cafe", ATTRS{idProduct}=="4012", TAG+="uaccess"
   ```

3. Start the program of this tally on the remote, with the cable in.
4. Stop tally. Only one program can use the dongle.
5. Run `tally radio --check`. It changes no pairing.
6. Press a key on the remote. Then run `tally radio --surface sofa`, with the name of your surface.
   It pairs the radio if necessary, gives the key over the cable if necessary, and measures with encrypted frames.
7. If the remote belongs to a Harmony Hub, the command stops. `--replace` makes the remote forget that Hub.
8. Pull the cable out of the remote, and run `tally radio --surface sofa` again.
9. Compare the result with [Simulated speeds](#simulated-speeds).
10. Add `"radio": "auto"` to the surface, start tally, and connect the cable once. Then the remote can use its radio.
11. Pull the cable out, and press some keys. Then wait for the display to go off, and press a key again.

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

The tools and the kernel come from Harmony-NG v4.1.3 (commit `ff610c344`). tally has copies of the tools in [`third_party/`](../third_party/README.md).
`./run harmony prepare DIR` makes a folder with everything. Do the stages in that folder.
It needs no other project. It downloads one file, the firmware of Logitech, from Logitech. If that fails, it uses a [private copy](../third_party/README.md#the-firmware-of-logitech).
The kernel is `6.18.65-harmony`. The Harmony-NG interface is not installed.

### Rules

- **Never write the bootloader.** The remote may then not start at all.
- Do not install U-Boot-NG. Its authors did not test it on this hardware.
- Do not change the kernel or `/kernel6/init` of Harmony-NG. The reset with Menu + Off also needs that script.
- Keep SSH independent of this program. It must start first, so that a bad program cannot lock you out.
- Keep the remote on USB, with a cable that also gives power, for each write to flash.
- Stop if a backup is not complete.

### Stages

1. Install the last firmware of Logitech, 4.15.330, with `python3 tools/harmony_firmware.py flash --target remote --firmware firmware/remote_102_4.15.330.hfw2`.
   The remote restarts and installs it by itself.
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
| Linux runs, but the screen does not react | Hold Off for about 8 s. The remote restarts. If the screen stays black for 30 s, press Off. See [Off](#off) |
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

The remote first shows the logo of Logitech, from the bootloader. Do not replace that one: it needs a write to the boot area.
`rcS` then shows the logo of Harmony-NG for at least 4 s. The word `none` in `/mnt/data/kernel6/boot-logo` switches it off.
So the program starts 9 s after Linux, not 12 s (measured). Until then, the text cursor of Linux can show. The program switches it off.

| File on the remote | What it is |
|---|---|
| `/data/init.sh` | Runs the starter. If the starter ends, BusyBox feeds the watchdog, so SSH stays |
| `/data/tally/start` | The starter, `remote/src/start.zig`. An update of the program does not change it |
| `/data/tally/a`, `/data/tally/b` | Two slots. Each has a version of the program, and its checksum |
| `/data/tally/state` | Which slot is good, which one is on trial, and the count of the tries |
| `/data/tally/refused` | The checksum of the last version that did not work, and how many times. 4: a person left it by a rollback |
| `/data/tally/kept` | The checksum of the last version that a person installed, and what tally had then |
| `/data/tally/failure` | The last failure. Each start of the remote writes it 8 times at most |
| `/data/tally/init.sh.before` | The `init.sh` from before the first install |
| `/tmp/tally/log`, `log.1` | The log, in RAM, 256 KB each. A restart removes it |

#### The rules

A new version goes in the slot that is not good. It is then on trial. One rule is for all versions: **each start counts, until the version is good.**

| State | A start counts | It becomes good | It fails | Then |
|---|---|---|---|---|
| On trial, with a good version behind it | On the flash, before each start | See below | After 3 starts. At once, if the screen or the touch chip does not work, or if tally does not answer for 5 minutes | The good version starts |
| Good, or the only version | On the flash, one time for each start of the remote. In RAM, each end | After 60 s | After 5 | The other version goes on trial, if it is whole and did not fail before. If not, the starter rests |
| At rest | | | | One more try after a key press in deep sleep. The next start of the remote counts from 0 |

- A version is good after 60 s, if the screen showed a picture and the touch chip answered.
  The program asks the chip each second, and no finger is necessary. If the chip was silent before the trial too, the version does not need these two.
  A version from tally must [also reach tally](#when-the-new-version-is-good). One from the installer does not need tally.
- A version that hangs the whole remote also ends, because the count is on the flash.
- The file `refused` has the version that failed last. The starter never puts it on trial by itself. So if both versions fail, there is one change and then a rest.
- A version that ended by itself each time is refused for good. If the remote restarted, a flat battery or a person can be the cause. Then this is one failure, and three are for good.
- The starter checks the checksum of a version before each start. If the good version is damaged, the other one starts.
- The starter writes to flash only when the remote or a trial starts, and when a version becomes good or fails.
- It does not use the date.

A page of tally can make each version fail, because the program shows what tally sends. Then the older version fails too, the newer one starts again, and the starter rests.
Repair tally or its config first, and restart the remote. SSH works at rest.
The program has no start without the pages of tally: that is one more state, for a fault that tally can repair.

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

- `./run harmony rollback` puts the other version on trial. If it fails, the last one comes back. If a version is on trial now, the good one starts.
  If the other version failed on this remote, the command stops. To put it on trial again, add `--failed`.
- `./run harmony uninstall` puts the old `init.sh` back, and removes `/data/tally` and the key of the link. If this computer has no backup, it uses the one on the remote. The remote then starts nothing by itself, as before the install.

After a rollback, tally does not send the version that you left. It sends the next one.

#### Off

No key switches the remote off. Hold Off for about 8 s to restart it. The start takes about 10 s.
The kernel driver does this (`harmony_msp430.c`, `msp430_power_hold`), so it also works when the program hangs.

One time, on 2027-01-01, the screen stayed black for about 30 s after this, until Dan pressed Off. Each later hold was a normal restart.
We do not know the cause. We also do not know if Off starts a remote that is really off.

#### When the remote does not come back

1. Wait five minutes. A version that fails has some tries, and then the other version starts.
2. Try SSH: `ssh root@192.168.2.1`. If it answers, read `./run harmony status` and `/tmp/tally/log`. Then roll back or install another version.
3. If SSH does not answer, make sure that the cable carries data and power.
4. Hold Off for about 8 s. The remote restarts. If the screen stays black for 30 s, press Off. SSH works before the program starts.
5. To stop all starts of tally, run this on the remote in that time: `touch /mnt/data/kernel6/ui-upgrade-pending; sync; reboot`.

### Updates over the link

tally has the program for the remote inside its own binary. If the remote runs another one, tally gives it this one, over the encrypted link.
So a new release of tally needs no SSH. An older tally also brings its older program back.

The first install with updates needs SSH: `./run harmony install --starter`.

#### Where the program comes from

| Choice | For | Against |
|---|---|---|
| In the binary of tally (chosen) | tally and the program are always of the same release, also with Nix and with a copy of only the binary. No path can be wrong. | The binary is about 270 KB larger, of 12 MB. The program must be built first. |
| A path in the config, to the file of the release | The binary does not change. | A person must update two files together. Nix needs a second download. |

- `./run release` builds the program with Zig first. Then it builds tally with the tag `harmony`, which takes the file in ([`harmony.go`](../harmony.go)).
- `go build` and `./run build` need no Zig. Such a tally has no program, and sends none.
- The Nix package is the binary of the release. So it has the program too.
- CI compares the program of the release with the one that it tested.
- The simulator sends a program only with `tally sim --program FILE`.
- The name of a version is the start of its SHA-256. It is on the info screen, in the log of tally, and in `./run harmony status`.
  So a release that does not change the program gives no update.

#### A version that a person installs

A version from `./run harmony install` stays while tally has the same program as at the first contact after the install.
So a released tally does not replace the build of a developer. The next release with another program does.

- The remote writes what tally had to `/data/tally/kept`, one time for each install.
- If tally had the same version as the one that you installed, the next release comes as usual.
- To keep your own build over releases, set `"update": false` in the surface.

#### What happens

1. The remote tells which version runs. tally tells which version it has.
2. If they differ, the remote asks for the file, four pieces at a time. It asks only while nobody uses it and no page loads.
   "Find me" and an open app (trackpad, keyboard, gamepad) are a use too.
   So a key press waits for four pieces at most. That is 16 ms on the radio.
3. The file stays in RAM. After a cut of the link, a change from the cable to the radio, or a deep sleep, the load goes on where it was. After a restart of the remote, it starts again.
4. When the display is off for a second and nothing runs, the program gives the file to the starter, and the starter checks the SHA-256.
   If an app was open, this waits for 4 s, because tally closes the app after 3 s of silence.
   The starter writes the file to the slot that is not good, and starts it on trial. The display then goes on for 30 s.

- The remote needs USB power, or a battery above 30%, for the load and for the start.
- On battery, the remote does not stay awake for a load. The load goes on at the next use.
- A program that a person started by hand takes no update, because nothing can start the old one again. An old starter takes none either.
- The version on the way shows on the info screen: "Update 40%", and "Update waits" when it waits for the display or for power.
- tally writes one line in the log for each change.

#### When the new version is good

The [rules of the starter](#the-rules) stay. There is one more: the version must get one piece of a program from tally.
It asks for the first piece also when it needs no update. So this shows that the messages, the key and the questions for a piece work.
It does not show that the version can unpack a file and start the starter. Only the simulated cases test that.
If a release breaks that part, install the next one with SSH.

- tally can be off at that time. The version then runs, and stays on trial. After three starts of the remote, the good version is back.
- After 5 minutes awake with no piece, the good version starts again. If that one has a link, the new version comes on trial again. It is still on the flash, so the starter does not write it again.
- After three such failures, the remote refuses the version. If tally is off, there is no second trial, so the count stays.
- The remote also refuses a version that failed the other rules. It tells tally, and takes only a version with another checksum.
- To try a refused version again, install it with SSH, or delete `/data/tally/refused`.

#### What never changes

A new tally must understand an old program, and an old tally a new program. An old starter must start each new program. So these parts are frozen:

- The four messages of `internal/player/wire/frozen`: Have, Offer, Need and Chunk. Their examples are in its `testdata`. Go and Zig read them, and no tool writes them again.
- The form of the file: the SHA-256 of the program, then the program as raw DEFLATE.
- The handshake and the sealed frame of [the secure link](#the-secure-link).
- What the program and the starter say to each other, in the table below. A test in `remote/src/slots.zig` fails if somebody changes it.

| From | What |
|---|---|
| Starter | The program starts with no arguments, and with `TALLY_STARTER=1` |
| Starter | `TALLY_RUNS`: the SHA-256 of this version. `TALLY_REFUSED`: that of the version that is refused for good |
| Starter | `TALLY_KEPT`, for a version that a person installed: 12 digits of what tally had then, or 12 dashes |
| Program | Bytes in its output: 0 each second, 1 when the screen and the touch chip work, 2 when a piece came from tally |
| Program | `/data/tally/start load SHA256 link`, with the new program as the input. If the starter takes it, it ends this program |
| Program | `/data/tally/start keep DIGITS` |
| Starter | The exit code: 0 done, 1 not taken, 3 not now |
| Both | `TALLY_ROOT`: a folder for all files, for a test. The program then also keeps its key there |

A new name can come. An old one stays, with its meaning.

If the versions of the other messages differ, tally opens a session in which only the frozen messages go. Keys, touches and pages do not work until the update ends.
A program from before these messages takes no update. Install a new one with SSH.

#### Who can send a program

- The remote takes a program only through the encrypted link. There is no other way, and no message without encryption.
- A person with the key and a radio near the remote can send any program. It runs as root, and stays after a restart.
  That person can then read all that the remote sends, and can type and move the pointer through tally.
- The cable gives a key to each computer that has the address of tally. So a person who has the remote in the hand and a cable can do the same.
- The key is as secret as the SSH key of the remote. If somebody read it, delete it on both sides, connect the cable, and install the program again with SSH.

#### What it costs

- **Flash.** Each update writes one slot one time: the program (270 KB) and its checksum. The state file gets three small writes.
  A load that does not end writes nothing. If the flash does not take the file, there is no other try until the program starts again.
- **Size.** The decompressor makes the program 25 KB larger. It halves the load: 124 KB, or 10,300 pieces.

| Carrier | Time of a load | Source |
|---|---|---|
| Cable, simulated in `qemu-arm` | Less than 2 s | Measured |
| Cable, on the remote | 3 to 5 s | Calculated: 2600 questions, and 1.0 ms for each one and its first answer |
| Radio, with no loss | 60 s | Measured with the model of the radio |
| Radio, with 5% loss | 115 to 130 s | Measured with the model of the radio |

The same model tells what a load does to the rest, in milliseconds. Each value is from 20 to 100 tries in `qemu-arm`:

| What | No loss | No loss, load | 5% loss | 5% loss, load |
|---|---|---|---|---|
| A key press to tally, in the middle | 3 | 3 | 3 | 3 |
| The same, 95% of the presses | 5 | 8 | 59 | 56 |
| A page change that needs no new shape, in the middle | 8 | 20 | 8 | 12 |
| The same, 95% of the changes | 9 | 24 | 374 | 408 |

These are times in which nobody uses the remote. A use stops the load until 0.3 s after the last key or touch.

## Build, test and run

```sh
mise install
./run remote               # the unit tests, the build for the remote, and the simulated cases
./run remote dist/screens  # the same, and keep the last screen of each case as a PNG in remote/dist/screens
```

- The binaries are `tally-remote` and its starter `tally-start`, in `remote/zig-out/bin`. They are static and need no libc. They run on Linux 6.18.
- `go run ./remote/tools/assets remote/src/assets/look.bin remote/tools/faces.txt` makes the shapes of the remote's own screens and the faces of its tests again.
- The simulated cases run that binary in `qemu-arm`, with files in place of the devices. They need `qemu-arm` or Nix.
- They do not simulate the screen driver or the battery. They simulate the data of the touch chip, but not its speed. Test these on the remote.
- The cases `radio`, `away`, `switch`, `cut` and `pair` use a model of the radio (`internal/radio/airsim`). So they need Go.

To run it from RAM, for a test on a remote where the start from flash is not installed:

```sh
ssh root@192.168.2.1 'cat > /tmp/tally-remote && chmod 755 /tmp/tally-remote' < remote/zig-out/bin/tally-remote
ssh root@192.168.2.1 '(setsid /tmp/tally-remote </dev/null >/tmp/remote.log 2>&1 &)'
```

To test the starter and an update from RAM too, give them a folder in `/tmp` as the root. Then nothing goes to the flash:

1. Stop each program of tally on the remote, and each program on this computer that uses UDP port 5578.
2. Build two versions, and set some names:

   ```sh
   (cd remote && mise exec -- zig build)
   B=remote/zig-out/bin; W=$(mktemp -d); H=root@192.168.2.1; T='TALLY_ROOT=/tmp/r /tmp/r/data/tally/start'
   cp $B/tally-remote $W/one; (cat $W/one; echo two) > $W/two
   ```

3. Make the folder on the remote. All devices are links, but the watchdog is a plain file:

   ```sh
   ssh $H 'rm -rf /tmp/r; mkdir -p /tmp/r/dev /tmp/r/tmp /tmp/r/data/tally /tmp/r/mnt/data; ln -s /sys /proc /tmp/r/
     for f in /dev/*; do [ $f = /dev/watchdog ] || ln -s $f /tmp/r/dev/; done; : > /tmp/r/dev/watchdog'
   ssh $H 'cat > /tmp/r/data/tally/start && chmod 755 /tmp/r/data/tally/start' < $B/tally-start
   ```

4. Start version one, as if it came from tally:

   ```sh
   ssh $H "$T load $(sha256sum < $W/one | cut -c1-64); rm /tmp/r/data/tally/kept" < $W/one
   ssh $H "($T run </dev/null >/dev/null 2>&1 &)"
   sleep 70; ssh $H "$T status"
   ```

5. Offer version two, with a key of its own for this test:

   ```sh
   XDG_STATE_HOME=$W/state go run . sim --no-deck --config examples/avdeck/layout.json --program $W/two
   ```

6. Leave the remote alone until its display goes off. In another terminal, look at `ssh $H 'cat /tmp/r/tmp/tally/log'`.
7. End: `ssh $H "$T stop; rm -rf /tmp/r"`.

To test the pages with no play-room device, run the simulator:

```sh
go run . sim --config examples/avdeck/layout.json --no-deck
```

With `--virtual-inputs`, the trackpad, the keyboard and the gamepad work on this computer. See [The virtual inputs](#the-virtual-inputs).

The program for the remote also runs in `qemu-arm` with the simulator:

1. Copy `examples/avdeck/layout.json` to `sofa.json`. In the copy, add `"listen": "127.0.0.1:5579"` and `"remote": "127.0.0.1:5580"` to the surface `sofa`.
2. Start the simulator: `go run . sim --config sofa.json --no-deck --speed 10`.
3. Run `python3 remote/tools/emulate.py QEMU OUT_DIR sim --peer 127.0.0.1:5579`. It walks through the pages, and saves the screens as PNG files.

For a simulated radio in place of the cable, do the steps once over the cable, because a radio gives no key. Then:

1. Add `"radio": "/tmp/dongle"` to the surface, and start the simulator again.
2. Add `--dongle /tmp/dongle --key ~/.local/state/tally-sim/tally/remote-sofa.key` to the last command.

## Order of work

1. Move the program into this repository, with its build and CI. Done.
2. Agree on the pages and the look, with a prototype on the remote. The prototype exists.
3. Write the messages, with the shared examples for Go and Zig. Done.
4. Connect the remote to `tally sim` over the cable. The code exists. Test it on the remote.
5. Add the tasks and the hints. Done: the page Progress.
6. Measure the battery for a night. Then install the start from flash. The code of the start exists.
7. Encrypt the messages, and pair the remote over the cable. Done. Test it on the remote.
8. Add the radio. The code exists. When the dongle is here, measure its delay before the design of the trackpad is final.
