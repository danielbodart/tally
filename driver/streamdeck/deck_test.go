package streamdeck

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"sync"
	"syscall"
	"testing"
)

func open(t *testing.T) (*Deck, *fake) {
	t.Helper()
	f := newFake()
	d, err := newDeck(f, Info{Model: Plus(), Path: "/dev/hidraw9", Serial: "S"}, ticker())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, f
}

func TestNewRefusesOtherModelsAndClosesTheTransport(t *testing.T) {
	m, _ := ModelByUSB(vendorElgato, 0x0080)
	for name, info := range map[string]Info{"MK.2": {Model: m}, "no model": {}} {
		f := newFake()
		if _, err := New(f, info); err == nil {
			t.Errorf("%s: no error", name)
		}
		select {
		case <-f.closed:
		default:
			t.Errorf("%s: the transport is open", name)
		}
	}
}

func TestSupportedComparesTheUSBIDs(t *testing.T) {
	m := Plus()
	m.Name = "renamed"
	if !m.Supported() {
		t.Error("a Plus with another name is not supported")
	}
	m.ProductID = 0x0080
	if m.Supported() {
		t.Error("another product ID is supported")
	}
}

func TestEventsInOrderWithTime(t *testing.T) {
	d, f := open(t)
	go func() {
		f.put(keys(1, 0, 0, 0, 0, 0, 0, 0))
		f.put(report(0x01, 0x03, 0x05, 0x00, 0x01, 2, 0, 0, 0xff))
		f.put(report(0x01, 0x02, 0x0a, 0x00, 0x01, 0x00, 0x2c, 0x01, 0x32, 0x00))
		f.put(keys(0, 0, 0, 0, 0, 0, 0, 0))
	}()
	want := []Event{
		{Kind: KeyDown, Index: 0},
		{Kind: DialTurn, Index: 0, Ticks: 2},
		{Kind: DialTurn, Index: 3, Ticks: -1},
		{Kind: Tap, Pos: image.Pt(300, 50)},
		{Kind: KeyUp, Index: 0},
	}
	var last Event
	for i, w := range want {
		e := <-d.Events()
		if e.At.IsZero() {
			t.Fatalf("event %d has no time", i)
		}
		// Events of one report have the time of that read.
		if i == 2 && !e.At.Equal(last.At) {
			t.Errorf("event 2: time %v, want %v", e.At, last.At)
		}
		if i != 2 && i > 0 && !e.At.After(last.At) {
			t.Errorf("event %d: time %v is not after %v", i, e.At, last.At)
		}
		last = e
		e.At = w.At
		if e != w {
			t.Errorf("event %d: got %+v, want %+v", i, e, w)
		}
	}
}

// The read loop waits when nobody reads Events: it does not drop events.
func TestBackPressureLosesNothing(t *testing.T) {
	d, f := open(t)
	const total = 1000
	// Before read eventBuffer+1, the loop sent the events of the first
	// eventBuffer reads. Now it waits to send event eventBuffer+1.
	for i := 0; i < eventBuffer+1; i++ {
		f.put(turnOf(i))
	}
	if n := len(d.Events()); n != eventBuffer {
		t.Fatalf("%d events wait, want %d", n, eventBuffer)
	}
	go func() {
		for i := eventBuffer + 1; i < total; i++ {
			f.put(turnOf(i))
		}
	}()
	for i := 0; i < total; i++ {
		e := <-d.Events()
		if e.Kind != DialTurn || e.Index != i%4 || e.Ticks != ticksOf(i) {
			t.Fatalf("event %d: got %+v, want dial %d ticks %d", i, e, i%4, ticksOf(i))
		}
	}
	if got := f.nRead.Load(); got != total {
		t.Errorf("%d reads, want %d", got, total)
	}
}

func ticksOf(i int) int { return i%100 + 1 }

func turnOf(i int) []byte {
	r := report(0x01, 0x03, 0x05, 0x00, 0x01, 0, 0, 0, 0)
	r[5+i%4] = byte(ticksOf(i))
	return r
}

func TestUnplug(t *testing.T) {
	d, f := open(t)
	f.put(keys(0, 0, 1, 0, 0, 0, 0, 0))
	f.fail(syscall.EIO)
	if e := <-d.Events(); e.Kind != KeyDown || e.Index != 2 {
		t.Fatalf("got %+v", e)
	}
	if e, ok := <-d.Events(); ok {
		t.Fatalf("Events is open: %+v", e)
	}
	if err := d.Err(); !errors.Is(err, syscall.EIO) {
		t.Errorf("Err: %v, want EIO", err)
	}
	f.mu.Lock()
	f.writeErr = syscall.ENODEV
	f.mu.Unlock()
	if err := d.SetBrightness(50); !errors.Is(err, syscall.ENODEV) {
		t.Errorf("write after unplug: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
	if err := d.Err(); !errors.Is(err, syscall.EIO) {
		t.Errorf("Err after Close: %v, want EIO", err)
	}
}

func TestCloseDuringRead(t *testing.T) {
	d, _ := open(t)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	// Close waits for the read loop, so Events is closed now.
	select {
	case _, ok := <-d.Events():
		if ok {
			t.Fatal("an event after Close")
		}
	default:
		t.Fatal("Events is open after Close")
	}
	if err := d.Err(); err != nil {
		t.Errorf("Err after Close: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}
	if err := d.SetKeyJPEG(0, payload(10)); !errors.Is(err, ErrClosed) {
		t.Errorf("SetKeyJPEG after Close: %v", err)
	}
	if err := d.SetBrightness(10); !errors.Is(err, ErrClosed) {
		t.Errorf("SetBrightness after Close: %v", err)
	}
	if _, err := d.Firmware(); !errors.Is(err, ErrClosed) {
		t.Errorf("Firmware after Close: %v", err)
	}
}

// Close does not hang when the read loop waits to send an event.
func TestCloseWhileEventsFull(t *testing.T) {
	d, f := open(t)
	for i := 0; i < eventBuffer+1; i++ {
		f.put(turnOf(i))
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for range d.Events() {
		n++
	}
	if n != eventBuffer {
		t.Errorf("%d events after Close, want %d", n, eventBuffer)
	}
}

// Images from many goroutines never mix: the parts of each image come
// one after the other. Run with -race.
func TestWritesDoNotMix(t *testing.T) {
	d, f := open(t)
	const each = 20
	var wg sync.WaitGroup
	for key := 0; key < Plus().Keys; key++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < each; i++ {
				if err := d.SetKeyJPEG(key, payload(2500)); err != nil {
					t.Error(err)
				}
				if err := d.SetBrightness(key); err != nil {
					t.Error(err)
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < each; i++ {
			if err := d.SetStripJPEG(image.Rect(200, 0, 400, 100), payload(3000)); err != nil {
				t.Error(err)
			}
		}
	}()
	wg.Wait()
	writes, _, log := f.snapshot()
	if len(writes) != (Plus().Keys*3+3)*each {
		t.Fatalf("%d writes", len(writes))
	}
	// Each write group starts at part 0, and its parts follow in order.
	for i := 0; i < len(writes); {
		w := writes[i]
		n := 3 // 2500 key bytes: 1016 + 1016 + 468; 3000 strip bytes: 1008 + 1008 + 984
		for p := 0; p < n; p++ {
			r := writes[i+p]
			if r[1] != w[1] || r[2] != w[2] || part(r) != p || (r[lastAt(r)] == 1) != (p == n-1) {
				t.Fatalf("write %d: part %d of the image at write %d is wrong: % x", i+p, p, i, r[:16])
			}
		}
		i += n
	}
	// No feature report comes between the parts of one image.
	run := 0
	for i, s := range log {
		if s == "w" {
			run++
			continue
		}
		if run%3 != 0 {
			t.Fatalf("feature report at %d, inside an image", i)
		}
		run = 0
	}
}

func part(r []byte) int {
	if r[1] == imageStrip {
		return int(binary.LittleEndian.Uint16(r[11:]))
	}
	return int(binary.LittleEndian.Uint16(r[6:]))
}

func lastAt(r []byte) int {
	if r[1] == imageStrip {
		return 10
	}
	return 3
}

// joined gives the data of image reports, put back together.
func joined(rs [][]byte) []byte {
	var b []byte
	for _, r := range rs {
		size := int(binary.LittleEndian.Uint16(r[13:]))
		b = append(b, r[stripHeaderSize:stripHeaderSize+size]...)
	}
	return b
}

func TestClear(t *testing.T) {
	d, f := open(t)
	if err := d.Clear(); err != nil {
		t.Fatal(err)
	}
	writes, features, log := f.snapshot()
	if len(features) != 1 || !bytes.Equal(features[0], []byte{0x03, 0x05, 0, 0, 0, 0}) {
		t.Fatalf("features: % x", features)
	}
	if log[0] != "f" {
		t.Errorf("the keys are not first: %v", log)
	}
	for _, w := range writes {
		if !bytes.Equal(w[:10], []byte{0x02, 0x0c, 0, 0, 0, 0, 0x20, 0x03, 0x64, 0x00}) {
			t.Fatalf("strip header: % x", w[:16])
		}
	}
	img, err := jpeg.Decode(bytes.NewReader(joined(writes)))
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, 800, 100) {
		t.Fatalf("size %v", img.Bounds())
	}
	for _, p := range []image.Point{{0, 0}, {399, 50}, {799, 99}} {
		r, g, b, _ := img.At(p.X, p.Y).RGBA()
		if r>>8 != 0 || g>>8 != 0 || b>>8 != 0 {
			t.Errorf("pixel %v is %d %d %d, want black", p, r>>8, g>>8, b>>8)
		}
	}
}

func TestFillStripColour(t *testing.T) {
	d, f := open(t)
	want := color.RGBA{R: 200, G: 40, B: 40, A: 255}
	if err := d.FillStrip(want); err != nil {
		t.Fatal(err)
	}
	writes, _, _ := f.snapshot()
	img, err := jpeg.Decode(bytes.NewReader(joined(writes)))
	if err != nil {
		t.Fatal(err)
	}
	r, g, b, _ := img.At(400, 50).RGBA()
	near := func(a uint32, b uint8) bool { d := int(a>>8) - int(b); return d >= -2 && d <= 2 }
	if !near(r, want.R) || !near(g, want.G) || !near(b, want.B) {
		t.Errorf("pixel is %d %d %d, want %v", r>>8, g>>8, b>>8, want)
	}
}

func TestSettersSendFeatures(t *testing.T) {
	d, f := open(t)
	if err := d.SetBrightness(70); err != nil {
		t.Fatal(err)
	}
	if err := d.FillKey(2, color.RGBA{R: 9, G: 8, B: 7, A: 255}); err != nil {
		t.Fatal(err)
	}
	if err := d.ShowLogo(); err != nil {
		t.Fatal(err)
	}
	if err := d.SetBrightness(101); err == nil {
		t.Error("brightness 101: no error")
	}
	_, features, _ := f.snapshot()
	if len(features) != 3 || features[0][2] != 70 || !bytes.Equal(features[1], []byte{3, 6, 2, 9, 8, 7}) || features[2][1] != 2 {
		t.Errorf("features: % x", features)
	}
}

func TestFirmwareAndSerial(t *testing.T) {
	d, f := open(t)
	fw := make([]byte, 32)
	copy(fw, append([]byte{0x05, 0x0c, 1, 2, 3, 4}, "1.01.000"...))
	sn := make([]byte, 32)
	copy(sn, append([]byte{0x06, 0x0c}, "A00WA0000001"...))
	f.mu.Lock()
	f.get[0x05], f.get[0x06] = fw, sn
	f.mu.Unlock()
	if s, err := d.Firmware(); err != nil || s != "1.01.000" {
		t.Errorf("Firmware: %q, %v", s, err)
	}
	if s, err := d.Serial(); err != nil || s != "A00WA0000001" {
		t.Errorf("Serial: %q, %v", s, err)
	}
	if d.Info().Serial != "S" || d.Info().Path != "/dev/hidraw9" {
		t.Errorf("Info: %+v", d.Info())
	}
}
