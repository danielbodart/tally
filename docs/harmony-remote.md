# The Harmony remote

tally has a second program, `tally-remote`. It runs on a Logitech Harmony touchscreen remote, in place of the software of Logitech.
The aim is a remote that shows the keys of the deck, and that controls the play room through tally.
The program is in [`remote/`](../remote/). It is Zig. tally itself stays Go.

This document gives the state, the hardware facts, the design rules, the messages, and the way to install and to recover.
[`av-control.md`](av-control.md) gives the devices and the layout of the play room.

## State

### What works now

These parts run on one remote, a Harmony Ultimate One:

- A prototype of the pages, in `remote/src/ui.zig`: the eight keys of the AV deck two across, and the pages of the live source.
  A tap on a source makes it live after 3 s, on the screen only. **It switches no real device.**
- While Sky is live, the hard keys send the IR codes of the Sky Stream remote, from the transmitter in the remote.
  While another source is live, a hard key only shows its name.
- The display and the key lights go off after 30 s. A key wakes them and also works. A touch only wakes them.
- Deep sleep on battery. A key or a lift of the remote ends it.
- An info screen: battery, memory, storage, Linux, radio version, speed and tilt. Hold Menu for 1 s to open it.
- A trackpad that moves the pointer of a computer over the USB network. It is a page of the PC source.
- Vibration for a tap, a hold and a source that is live.

The program runs from RAM. A restart of the remote removes it.

### What is only planned

- The connection to tally. The remote does not talk to tally yet, and it does not show live states.
- The radio. No message went over the air yet.
- A start from flash, with a fallback to the last good program.
- A gamepad (tilt, with the arrows as its directions), a "find my remote" alert, and an IR fallback when tally does not answer.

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

## Design rules

These are Dan's decisions.

1. **No duplicates.** If a function has a hard key, the touchscreen does not show it. For example, no page shows the volume.
2. **The hard keys follow the live source.** The arrows go to Sky when Sky is live, and to the Blu-ray player when it is live.
3. **A swipe to the left or right shows the next page.** It is equal to one turn of the controls dial of the deck.
   The pages wrap round, as the dial does.
4. **A page is at least 80% full.** One screen shows about 5 keys. A group of controls starts a new page only when the page before it is that full.
   If not, the group stacks below on the same page. A key that shows in part at the bottom tells that there is more.
5. **The skip keys have two functions.** A short press is Previous or Next. A hold is Rewind or Forward.
6. **The first page has the keys of the deck**, two across. The order is row 1 and then row 2 of the deck, from left to right.
7. **A small black gap** of 4 pixels is between two keys, as on the deck. Each key is thus 116 × 116.
8. **The look is the look of the deck**: the same faces, colours, states and fonts.
9. **A page that is too tall scrolls up and down.**
10. **tally drives the screen.** The program on the remote only plays what tally sends.
11. **Each surface is independent.** The deck and the remote share only the state of the devices.

The keys of the deck give this list:

| Left | Right |
|---|---|
| Sky | Google TV |
| Blu-ray | All off |
| Switch | PC |
| PlayStation | Lights |

### Considered and not chosen: a concertina

A concertina is one long list with the groups of controls collapsed. A tap opens a group.
Dan prefers the swipe. It is the same movement as the dial, so the deck and the remote work alike, and it can wrap round.
Rule 1 also leaves few pages, so there is little to collapse.

### Where each control goes

This table comes from `examples/avdeck/layout.json`. A name in **bold** has no agreed hard key yet: see [Open questions](#open-questions).

| Source | Controls of the deck | Hard keys | Touchscreen |
|---|---|---|---|
| All | Dial: Volume, push to mute | Volume +, Volume -, Mute | |
| All | Dial: Input | | Nothing: the keys of the first page select the source |
| All | Dial: Brightness (of the deck) | | Nothing |
| All | Key: All off (hold) | Power, held (proposal) | First page |
| Sky | Navigation | Arrows, OK, Back | |
| Sky | Play: Play, Home, Colours, Options | Play and Pause, Home, a colour key, Menu | |
| Google TV | Navigation | Arrows, OK, Back | |
| Google TV | Transport: Rewind, Play, Forward, Stop | Rewind and Forward (hold), Play and Pause, Stop | |
| Google TV | Transport: Prev, Next | Rewind and Forward, short press | |
| Google TV | Menus: Home, Info | Home, Info | |
| Blu-ray | Navigation | Arrows, OK, Back | |
| Blu-ray | Transport: Rewind, Play, Forward, Stop | Rewind and Forward (hold), Play and Pause, Stop | |
| Blu-ray | Transport: Prev, Next | Rewind and Forward, short press | |
| Blu-ray | Menus: Home, **Top menu**, **Pop-up** | Home | Page of the source |
| All but idle | Sound: Sound mode | | Page of the source |
| Idle | Nothing live: text and status | | Status page (proposal) |

- Sky has one colour key, so all four colour keys send it.
- Each source then has two pages: the keys, and one page of its own, with its name as the title. The PC also has the trackpad.
- The CEC keys and the sound modes are not tested on the devices. See `av-control.md`.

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

- Where are Top menu and Pop-up of the Blu-ray player: Menu, DVR, Guide, or the page of the source, as in the prototype?
- Which hard key goes back to the first page? Home and Star have functions on Sky.
- Which page shows when the remote wakes?
- The prototype opens the trackpad when the PC is live. Is that right?
- Does a hold of Power do "All off"? Does the All off key then stay on the first page, which rule 1 does not allow?
- How do the tasks, the hints and a failed press of the deck show on the remote?
- What does a hard key do when nothing is live?

## Messages

The cable and the radio are two carriers of the same messages. In tally, one interface has two implementations.
The rest of tally does not know which one is in use.

### The size

**A message has at most 25 bytes of data.** That is the payload of one application frame of the radio
(`docs/HARMONY_RF_PROTOCOL.md` of Harmony-NG, sections 3.1 and 3.2). The cable keeps the same limit.
Thus a design that works on the cable also fits the radio.

### Principles

1. **Totals, not steps.** A message gives the total movement, or the count of clicks. The receiver takes the difference from the last one.
   So a lost message costs nothing when the next one comes.
2. **A repeat does no harm.** The sender sends the last state three more times, 30 ms apart, because no later message replaces it.
3. **A session number.** It changes when the program starts. The receiver then starts to count again, and does nothing for the first message.
4. **A sequence number.** The receiver ignores a message that is older than the last one.
5. **A hello.** The other side says hello each second. The remote answers at once, and learns where to send. After 3 s with no hello, the remote shows "No computer".

A key press must be sure and must come once. Its message needs an answer. A count of presses for each key gives this with principles 1 and 2.

### The trackpad message (exists)

`remote/src/pad.zig` sends it, and `remote/tools/trackpad.py` reads it. It goes over UDP, port 5577. Numbers are little endian.
It has 22 bytes. The first four bytes are for the cable only: on the radio, the frame has its own type.

| Bytes | Field |
|---|---|
| 0 to 3 | `TPS1` |
| 4, 5 | Session |
| 6, 7 | Sequence number |
| 8 | Buttons that are down: bit 0 left, bit 1 right |
| 9 | Count of taps |
| 10 | The radio that the computer imitates: 0 none, 1 10 ms, 2 50 ms with losses |
| 11 | Count of right clicks by touch |
| 12, 13 | Total movement across, in units of the touch sensor |
| 14, 15 | Total movement down |
| 16, 17 | Total steps of the wheel |
| 18 to 21 | Time on the remote, in microseconds |

The hello has 8 bytes: `TPH1`, then 4 bytes of the computer's choice. The answer is `TPR1` with the same 4 bytes.

### More messages (proposal)

Nothing here exists yet.

| Direction | Message | Data |
|---|---|---|
| Remote to tally | Hello | Version, session, battery, power source. The remote asks for each shape that it does not have |
| Remote to tally | Keys | The hard keys that are down, and a count for each press |
| Remote to tally | Touch | The page, the control, and tap, hold or double tap |
| Remote to tally | Pointer | The trackpad message |
| tally to remote | Page | The faces, their places, and the id for a touch on each one |
| tally to remote | Face | The shapes, their places and colours, and a movement |
| tally to remote | Shape | One part of a shape: its id, its place and the bytes |
| tally to remote | Feedback | Vibration, a hint, or "find me" |

Go and Zig must not drift apart. So both read the same file of example messages in their tests.

### The screen is a player

**tally decides everything that the screen shows. The program on the remote is a player that knows no source and no page.**
So a new design, a new key or a new page needs no new program on the remote.

The remote keeps these things, and tally names them by an id:

| Thing | What it is | Its size |
|---|---|---|
| Shape | The outline of one filled area: an icon, a letter, the border of a key | 16 to 800 bytes, about 110 on average |
| Face | A list of shapes, each with a place and a colour | About 60 bytes (an estimate) |
| Page | A list of faces, each with a place, a scroll range, and an id for a touch | Some bytes for each face |

- tally makes the shapes from its own SVG (`look/render/raster/vector.go`). The remote gets no SVG and no font.
- The id of a shape comes from its bytes. The remote asks only for a shape that it does not have. Thus each letter goes over the radio once.
- The remote draws a face one time, and keeps the picture. A scroll or a swipe only copies pictures.
- **The remote does the movement by itself**, because the radio is too slow for each picture: the scroll, the swipe, the ring of a hold, the ring that goes round, a blink, the shake of a failure.
  tally sends only what moves, from where, to where and how long.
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

This is a proposal, from a study of the code. Nothing here exists yet.

The engine draws to one `Surface` with 8 keys and 4 dials. The deck and the remote must work at the same time.
**The proposal is one engine with a list of screens.** The one-loop rule of [`architecture.md`](architecture.md) stays.

| Each screen has its own | All screens share |
|---|---|
| Page, place in the controls, slide | Sources, actions, modules and lanes |
| Gestures and holds | The state, the running count and the failure of each key |
| Sleep | The live source |
| The rate of the navigation steps | The work queue |

Two options are worse:

- Two engines would mount each module twice: two connections to the Denon, and no order between two commands to one device.
- An adapter that copies the deck cannot have its own page. A lost remote would also reset the deck.

The stages:

1. Give each input event the id of its screen. A lost screen then resets only itself.
2. Draw each key on every screen, with gestures for each screen.
3. Split the strip controls: the live source is shared, and the place in the controls is not.
4. Add the remote and its hard keys. A hard key searches all the controls of the live source, not only those that show.
   A block has no id now, so it needs a field that names its hard key.

The dials, the big views, the configuration mode and the brightness stay on the deck.
The remote draws the ring of a hold by itself, because the engine draws it again each 40 ms.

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
| The program ends or hangs | Restart the remote. The program was only in RAM |
| Linux runs, but the screen does not react | Hold Off for about 8 s |
| The new kernel does not answer after the install | The next restart starts the stock kernel. No action |
| A cut write of the kernel | The bootloader starts the second kernel. Run the install again |
| You want the stock system | `tools/rollback_remote_kernel6.py --backup DIR`, or `--kernel2` |
| You want the stock state, with no settings and no SSH | Hold Menu + Off for about 20 s |
| `/kernel6/init` is damaged | Open the remote, and use its serial connection. We did not test this |
| A hang in deep sleep | You may have to disconnect the battery. We did not see this |

**Do not hold Menu and Off together in normal use.** That is the reset.

### A start from flash (planned)

- Keep two versions of the program. The new one is on trial until the screen, the keys and the carrier work.
- After three crashes in 60 s, start the last good version.
- Add this only after the battery test, because a program that does not sleep empties the battery.

## Build, test and run

```sh
mise install
./run remote               # the unit tests, the build for the remote, and the simulated cases
./run remote dist/screens  # the same, and keep the last screen of each case as a PNG in remote/dist/screens
```

- The binary is `remote/zig-out/bin/tally-remote`. It is static and needs no libc. It runs on Linux 2.6.37 and 6.18.
- `go run ./remote/tools/assets remote/src/assets` draws the images of the prototype again, with the look of tally.
- The simulated cases run that binary in `qemu-arm`, with files in place of the devices. They need `qemu-arm` or Nix.
- They do not simulate the screen driver, the touch chip, the radio or the battery. Test these on the remote.

To run it on a remote with SSH:

```sh
ssh root@192.168.2.1 'cat > /tmp/tally-remote && chmod 755 /tmp/tally-remote' < remote/zig-out/bin/tally-remote
ssh root@192.168.2.1 '(setsid /tmp/tally-remote </dev/null >/tmp/remote.log 2>&1 &)'
```

To test the trackpad over the cable, your user needs write access to `/dev/uinput`:

```sh
python3 remote/tools/trackpad.py --minutes 120
```

Then tap PC on the remote. Green, Yellow and Red select no delay, 10 ms, and 50 ms with 15 of 100 messages lost.

## Order of work

1. Move the program into this repository, with its build and CI. Done.
2. Agree on the pages and the look, with a prototype on the remote. The prototype exists.
3. Write the messages, with the shared examples for Go and Zig.
4. Connect the remote to `tally sim` over the cable: live keys first, then hard keys.
   For this, the engine must serve the deck and the remote at the same time, each with its own page.
5. Add the pages, the tasks and the failures.
6. Measure the battery for a night. Then add the start from flash.
7. Add the radio when the dongle is here. Measure its delay before the design of the trackpad is final.
