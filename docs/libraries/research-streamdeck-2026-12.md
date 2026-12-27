# 01 — Go Stream Deck libraries for the tally port

Date: 2026-12-26. Scope: Stream Deck + (USB 0fd9:0084) on Linux first, Windows later.
All code was cloned into `/tmp/claude-1000/s/721201628356/scratchpad/goport/src/` and read only. No build or test was run.

## 1. Verdict

**Write our own small library. Use a pure-Go HID package for the transport.**

- Make a new repo (for example `github.com/danielbodart/streamdeck`, MIT). Start with the Stream Deck + only.
- Use `rafaelmartins.com/p/usbhid` (BSD-3, pure Go, hidraw on Linux, `hid.dll` + `WriteFile` on Windows) as a normal Go module dependency. Put it behind a small `Transport` interface, so we can replace it with our own hidraw code if it fails us.
- The library must accept **pre-encoded JPEG bytes** for keys and for strip regions. tally owns the JPEG encoder (see section 5, "JPEG 4:4:4"). This is a hard requirement for visual parity.
- Use `NJannasch/streamdeck-go` as a reference for packet layouts only (MIT). Do not depend on it and do not fork it.

Reasons, short:

1. No library meets visual parity. All Go libraries encode with `image/jpeg`, which always writes 4:2:0 chroma subsampling. tally today sends 4:4:4 JPEG at quality 100 (jpeg-js). The red "muted" key and other saturated colours will smear with 4:2:0. Neither pure-Go library lets us send pre-encoded JPEG to a strip region.
2. The two pure-Go libraries have event-model defects that break the new long-press feature (section 3).
3. The other libraries with real Plus support all use cgo (hidapi or libusb). This breaks the static `CGO_ENABLED=0` release model.
4. The Plus protocol is small and well documented by Elgato. A Plus-only library is about 600–900 lines of Go plus tests (section 6).

## 2. Candidates

| Library | Licence | Plus support | cgo | HID on Linux | HID on Windows | Activity |
|---|---|---|---|---|---|---|
| github.com/NJannasch/streamdeck-go | MIT | Yes (keys, dials, touch, strip region) | No | hidraw via `github.com/buglloc/usbhid` | `hid.dll` via buglloc/usbhid | 3 commits, all 2026-09-13; 2 stars; 0 issues; no releases |
| rafaelmartins.com/p/streamdeck (source: https://git.rafaelmartins.com/rafaelmartins/streamdeck, Forgejo) | BSD-3-Clause | Yes (keys, dials, touch, strip region) | No | hidraw via `rafaelmartins.com/p/usbhid` | `hid.dll` + overlapped `WriteFile` | 10 commits, 2025-07-27 to 2026-09-05; single author; no tags |
| github.com/SKAARHOJ/go-streamdeck | MIT | Yes (keys, dials, touch push/hold, swipe, strip region) | **Yes** (SKAARHOJ/hid, karalabe fork) | hidapi/libusb | hidapi | Active (2026-11-03); 68 commits |
| github.com/unix-streamdeck/driver | MIT | Yes (Plus and Plus XL) | **Yes** (bearsh/hid, bundled hidapi + libusb) | hidapi/libusb | hidapi | 2026-08-05; 15 stars |
| github.com/Luzifer/streamdeck/v2 | Apache-2.0 | Not found in code | **Yes** (sstallion/go-hid = hidapi) | hidapi | hidapi | Active (2026-12) |
| github.com/dh1tw/streamdeck | MIT | No | **Yes** (bearsh/hid) | — | — | 2025-09 |
| magicmonkey/go-streamdeck, muesli/streamdeck, Doridian/go-streamdeck | MIT | No | **Yes** (karalabe/hid) | — | — | 2023 or no Plus |

Only the first two are pure Go with Plus support. The rest are out because of cgo. Sections 3 and 4 look at the two in detail.

### HID backends (both pure Go)

- `rafaelmartins.com/p/usbhid` (BSD-3): upstream. 57 commits, 2023-01 to 2026-10. Linux: walks `/sys/bus/usb/devices`, parses the report descriptor, opens `/dev/hidrawN`, uses `flock(LOCK_EX|LOCK_NB)` for exclusive open, `read`/`write` for reports, `HIDIOCGFEATURE`/`HIDIOCSFEATURE` ioctls for feature reports. Windows: SetupAPI + `hid.dll` + overlapped `ReadFile`/`WriteFile` through `syscall`/`x/sys`. macOS: IOKit via `ebitengine/purego` (no cgo). Imports only `purego`.
- `github.com/buglloc/usbhid` (BSD-3): a fork of the above. Adds VID/PID filter on enumerate, a lock file on Windows, Go 1.26. Active (Dependabot, 2026-12). 0 stars.

Both are fine for Linux. On Linux, Go puts the hidraw fd in the netpoller, so `Close` unblocks a pending `Read`, and an unplug makes `Read` return `EIO`. One small defect in both: `close()` sets `d.extra.file = nil` while another goroutine can be in `Read`. This is a data race that `-race` reports. In practice the read returns `os.ErrInvalid` and the loop ends.

## 3. NJannasch/streamdeck-go

Size: about 1,400 lines of library code (`deck.go` 710, `image.go` 205, `model.go` 137, `watcher.go` 136, `animation.go` 121), plus 328 lines of tests. 17 models in one table.

### API shape

- `Devices() []DeviceInfo`, `Open()`, `OpenBySerial(s)`, `OpenDevice(info)`.
- `Deck` has four channels: `Events()` (keys), `DialEvents()`, `TouchEvents()`, `Errors()`, plus `Done()`.
- Images: `SetKeyImage(key, image.Image)`, `SetKeyImageData(key, []byte)` (pre-encoded JPEG), `SetTouchscreenImage(x, y, image.Image)` (partial region, command 0x0C), `SetWindowImage`, `SetLCDImage`.
- Settings: `SetBrightness`, `Reset`, `SetLCDColor`, `SetKeyColor`, `SetSleepTimeout`, `SleepTimeout`, `FirmwareVersion`, `SerialNumber`, `UnitInfo`.
- Hot-plug: `WatchDevices(ctx, interval)` and `Reconnect(ctx, serial, interval)` poll enumeration.

This is the best API shape of the candidates: channels, a clean close, and reconnect.

### Plus coverage against the Elgato spec

| Item | Status |
|---|---|
| Key image (cmd 0x07, 120×120 JPEG, no rotation, 1016-byte chunks) | Correct |
| Partial window image (cmd 0x0C, X/Y/W/H at +0x02..+0x09, done at +0x0A, chunk index UINT16 at +0x0B, size UINT16 at +0x0D, data at +0x10) | Correct |
| Key input (cmd 0x00, bytes from +0x04) | Correct |
| Encoder press / rotate (cmd 0x03, type at +0x04, INT8 values from +0x05) | Correct |
| Touch tap / long press / flick (cmd 0x02, type at +0x04, UINT16 LE X/Y, end X/Y for flick) | Correct |
| Brightness (feature 0x03, `[0x08, pct]`, 32 bytes) | Correct |
| Show logo / reset (feature 0x03, `[0x02]`) | Correct |
| Serial and firmware for the Plus | **Probable bug.** `plusModel` sets `serialOffset = 4`, `firmwareOffset = 4`. The spec puts the serial at report byte 0x02 (payload offset 1) and the version string at 0x06 (payload offset 5). The generic gen2 model uses 1 and 5, which is correct. The Plus override cuts the first characters of the serial and adds a checksum byte to the version. tally reads the serial from sysfs, so this has low impact. |
| Enumeration / reconnect | Polls; works. |

### Defects that matter for tally

1. **Events are dropped when a channel is full** (`select { case ch <- e: default: }`). A lost key release leaves a key "held", so the long-press action fires by mistake. A lost dial tick changes volume steps. tally needs a lossless, ordered event stream.
2. **Three separate channels.** Order between a key event, a dial event and a touch event is lost. This is mostly harmless, but one ordered stream is simpler.
3. **No timestamps** on events. Long press needs the time of the press. tally can stamp on receipt, which is good enough.
4. **No pre-encoded strip write.** `SetTouchscreenImage` always resizes (CatmullRom) and encodes with `image/jpeg` at quality 95, which is 4:2:0. Keys have `SetKeyImageData`, the strip has no equivalent. Visual parity fails on the strip.
5. **Hardware-unverified.** `CAPABILITIES.md` says that only the MK.2 was tested on hardware. The Plus support is from packet tests.
6. **Provenance.** The whole repo is one day of commits with an `AGENTS.md`. It reads as machine-written. There are no users, issues or releases. As a dependency, it has no track record. As a fork, we would own 17 models that we cannot test.

Tests: packet-level tests with a fake transport (brightness, key transitions, image chunk reassembly, Plus control parsing, Neo, GIF, close). Reasonable for its size. No race tests.

## 4. rafaelmartins.com/p/streamdeck

Size: about 2,400 lines of library code (`device.go` 724, `image.go` 787, `input.go` 608, `models.go` 280), plus about 250 lines of tests. Models: Mini, MK.2 (+ Original V2 alias), Plus, Neo.

### API shape

- `Enumerate()`, `GetDevice(serial)`, then `Open()`, `Close()`.
- Callback model: `AddKeyHandler`, `AddDialSwitchHandler`, `AddDialRotateHandler(delta int8)`, `AddTouchStripTouchHandler(type, point)`, `AddTouchStripSwipeHandler(origin, destination)`. `Listen(errCh)` blocks and calls the handlers.
- Hold time: in a key handler, `k.WaitForRelease()` returns the hold duration.
- Images: `SetKeyImage`, `SetKeyImageFromReader/File/FS`, `SetTouchStripImageWithRectangle(img, rect)`, colour fills, `SetBrightness`, `GetFirmwareVersion`, `Reset`.

### Plus coverage against the Elgato spec

| Item | Status |
|---|---|
| Key image header | Correct (chunk index sent as one byte; high byte is always 0; limit 256 chunks) |
| Partial strip image header | Correct, same note on the chunk index |
| Key, encoder, touch (tap, long, swipe with coordinates) parsing | Correct |
| Brightness, reset, firmware | Correct offsets |
| Serial | From USB descriptor (sysfs) only |
| Hot-plug / reconnect | **None.** `Listen` returns an error on unplug. The caller must enumerate again. |

### Defects that matter for tally

1. **Every handler call runs in a new goroutine.** Rotation ticks, presses and touches can reach the application out of order. Two quick dial ticks can arrive reversed; a press handler can run after the release.
2. **No write lock.** `SetKeyImage` and `SetTouchStripImage*` send their chunks without a mutex. Two goroutines that draw at the same time interleave chunks and corrupt images. Because handlers run in goroutines, this happens easily.
3. **No pre-encoded JPEG path.** The `FromReader` functions decode and re-encode. Encoding is `image/jpeg` quality 100, which is 4:2:0. Visual parity fails on keys and strip.
4. **`Close` clears all keys and the strip first.** On a lost device, this gives extra write errors. tally already clears on stop, so this side effect is not needed.
5. **Few tests.** Image transform tests and one input test. No packet tests for the Plus.
6. Self-hosted forge with a vanity import path. The Go module proxy caches it, so the risk is low, but issues and pull requests are not on GitHub.

## 5. Gaps in all candidates

- **JPEG 4:4:4.** tally today calls `openStreamDeck(path, { jpegOptions: { quality: 100 } })`. `@julusian/jpeg-turbo` is not installed, so `jpeg-js` 0.4.4 encodes. Its SOF0 writes sampling factor `0x11` for Y, Cb and Cr: 4:4:4. Go's `image/jpeg` writer says "We use 4:2:0 chroma subsampling" and has no option. Every Go library above uses it. For parity, tally needs a 4:4:4 baseline encoder. Plan: copy the stdlib `image/jpeg/writer.go` (BSD-3, about 600 lines) into tally, and change the sampling to 1×1 for all components. At quality 100 all quantisation values are 1, so output differs from jpeg-js only by DCT rounding (±1 level). Verify by decoding both and comparing pixels on the existing render fixtures.
- **Long press on keys** is application logic in every library. The library must give ordered, lossless down/up events. tally runs the timer, fires the long action while held, and shows the hold feedback.
- **Touch tap vs long tap vs swipe**: the firmware classifies the gesture and sends one event after the touch ends (spec: "Touch and release are not separate events"). So there is no "touch down" event. Visual feedback while the finger is on the strip is not possible. tally can only react after release. Long tap is the firmware's own threshold, not ours.
- **Unplug detection**: tally's TS code polls `listStreamDecks()` every 2 s because "an unplugged deck does not always say so". Keep the poll in Go too. With hidraw a read normally returns `EIO` on unplug, but the poll is cheap.

## 6. Own library: size and API

### Size estimate (Plus only)

| Part | Lines (approx.) |
|---|---|
| Model table (Plus) + protocol constants | 60 |
| Packet builders (key image 0x07, region 0x0C, full window 0x0B) | 80 |
| Feature reports (brightness, show logo, fill key, fill LCD, sleep, serial, firmware, unit info) | 120 |
| Input parser (keys, encoders press/rotate, touch tap/long/flick) | 100 |
| Deck: open, read loop, one ordered event channel, write mutex, close, error | 180 |
| Enumerate + watch (poll) | 80 |
| Transport interface + usbhid adapter | 50 |
| **Library total** | **about 670** |
| Tests: golden packets from the spec, parser cases, fake transport, chunking, close/unplug, `-race` | 400–500 |
| Optional own Linux hidraw transport (instead of usbhid) | 200 |

Other models later: the gen2 family (MK.2, XL, Neo, Plus XL) shares the 0x07 key header and the 0x03 feature reports. Each model adds a table row plus a transform flag (flip, rotate). The Mini and Original (BMP, legacy protocol) add about 150 lines.

### API sketch

```go
package streamdeck

type Model struct {
    Name                 string
    ProductID            uint16
    Keys, Columns        int
    KeySize              image.Point     // 120×120 on the Plus
    Dials                int
    Strip                image.Rectangle // 0,0–800,100 on the Plus
}

type Info struct {
    Path, Serial string
    Model        Model
}

func List() ([]Info, error)                 // supported decks only
func Open(path string) (*Deck, error)       // exclusive (flock)

type Deck struct{ /* transport, write mutex, events */ }

func (d *Deck) Info() Info
func (d *Deck) Events() <-chan Event        // one channel, ordered, never drops; closes on error or Close
func (d *Deck) Err() error                  // why Events closed (nil after Close)
func (d *Deck) Close() error                // idempotent; does not draw

// Images take JPEG bytes; the caller encodes (tally: 4:4:4, quality 100).
func (d *Deck) SetKeyJPEG(key int, jpeg []byte) error
func (d *Deck) SetStripJPEG(r image.Rectangle, jpeg []byte) error
func (d *Deck) FillKey(key int, c color.RGBA) error
func (d *Deck) FillStrip(c color.RGBA) error
func (d *Deck) SetBrightness(percent int) error
func (d *Deck) ShowLogo() error
func (d *Deck) SetSleep(time.Duration) error
func (d *Deck) Firmware() (string, error)

type Event interface{ At() time.Time }      // time of the HID read

type KeyDown  struct{ Key int; T time.Time }
type KeyUp    struct{ Key int; T time.Time }
type DialDown struct{ Dial int; T time.Time }
type DialUp   struct{ Dial int; T time.Time }
type DialTurn struct{ Dial, Ticks int; T time.Time } // + = clockwise
type Tap      struct{ Pos image.Point; T time.Time }
type LongTap  struct{ Pos image.Point; T time.Time }
type Swipe    struct{ From, To image.Point; T time.Time }

// Transport hides the HID package; tests use a fake.
type Transport interface {
    Read() ([]byte, error)          // one input report, report ID first
    Write(report []byte) error      // one output report, 1024 bytes on the Plus
    GetFeature(id byte) ([]byte, error)
    SetFeature(report []byte) error
    Close() error
}
```

Design rules:

- The read loop sends to `Events()` with a blocking send (back-pressure), not a drop. The device buffers while tally is busy.
- One mutex covers each multi-chunk image write, so chunks never interleave.
- Key index 0 is top left. Dial index 0 is left. Strip coordinates are logical (no rotation on the Plus).
- The library does no image scaling, no fonts and no rendering.
- The key area inset/offset and the four 200×100 segments stay in tally (`LCD.segment`), as now.

## 7. Risks

- Our own library is new code on real hardware. Mitigation: golden-packet tests from the Elgato tables, then one hardware smoke test (keys, dials, tap, long tap, swipe, region writes at x = 0/200/400/600, brightness, unplug/replug).
- `rafaelmartins.com/p/usbhid` is a one-person project on a self-hosted forge. Mitigation: pin the version; the Transport interface lets us swap to `buglloc/usbhid` or 200 lines of own hidraw code.
- The 4:4:4 encoder copy must be checked for parity against jpeg-js output, pixel by pixel, on the current render fixtures.
- The Elgato page does not give a chunk size. 1024-byte output reports (1016 or 1008 bytes of data) match all libraries and the SKAARHOJ USB capture.
- Windows: the usbhid Windows path is untested by us. A pending overlapped read may not end on `Close`. Check this when the Windows providers come.

## Sources

- Elgato HID, Stream Deck +: https://docs.elgato.com/streamdeck/hid/stream-deck-plus
- Elgato HID, general reference: https://docs.elgato.com/streamdeck/hid/general
- https://github.com/NJannasch/streamdeck-go
- https://git.rafaelmartins.com/rafaelmartins/streamdeck (go-import from https://rafaelmartins.com/p/streamdeck)
- https://git.rafaelmartins.com/rafaelmartins/usbhid, https://github.com/buglloc/usbhid
- https://github.com/SKAARHOJ/go-streamdeck, https://github.com/unix-streamdeck/driver, https://github.com/Luzifer/streamdeck, https://github.com/dh1tw/streamdeck
- pkg.go.dev search: https://pkg.go.dev/search?q=streamdeck&m=package
- tally: `~/Projects/tally/src/deck.ts`, `node_modules/@elgato-stream-deck/node-lib/dist/jpeg.js`, `node_modules/jpeg-js/lib/encoder.js`
- Go stdlib: `$GOROOT/src/image/jpeg/writer.go` (lines 332 and 573: 4:2:0 only)
