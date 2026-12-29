package streamdeck

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"sync"
	"time"
)

// eventBuffer is the room in the Events channel. When it is full, the
// read loop waits: it never drops an event. The kernel keeps the reports
// that come in the meantime.
const eventBuffer = 64

// Deck is one open deck. Its methods are safe for use from more than one
// goroutine. One mutex covers each write, so the parts of two images
// never mix.
type Deck struct {
	t    Transport
	info Info

	events   chan Event
	done     chan struct{} // closed by Close
	loopDone chan struct{} // closed when the read loop ends
	once     sync.Once
	closeErr error

	// wmu makes the writes go one at a time, each one whole.
	wmu    sync.Mutex
	closed bool // under wmu

	mu  sync.Mutex
	err error // under mu: why the read loop ended
}

// New makes a Deck on a transport (for tests and other systems). The deck
// owns the transport: Close closes it. If the model is not supported, New
// closes the transport and gives an error.
func New(t Transport, info Info) (*Deck, error) {
	return newDeck(t, info, time.Now)
}

func newDeck(t Transport, info Info, now func() time.Time) (*Deck, error) {
	if !info.Model.Supported() {
		_ = t.Close()
		return nil, fmt.Errorf("streamdeck: %s is not supported", modelName(info.Model))
	}
	d := &Deck{
		t:        t,
		info:     info,
		events:   make(chan Event, eventBuffer),
		done:     make(chan struct{}),
		loopDone: make(chan struct{}),
	}
	go d.read(now)
	return d, nil
}

func modelName(m Model) string {
	if m.Name != "" {
		return m.Name
	}
	return fmt.Sprintf("the device %04x:%04x", m.VendorID, m.ProductID)
}

// read reads input reports until an error or Close, and sends their
// events in order.
func (d *Deck) read(now func() time.Time) {
	defer close(d.loopDone)
	defer close(d.events)
	p := NewParser(d.info.Model)
	var evs []Event
	for {
		r, err := d.t.Read()
		if err != nil {
			select {
			case <-d.done:
			default:
				d.mu.Lock()
				d.err = err
				d.mu.Unlock()
			}
			return
		}
		evs = p.Parse(r, now(), evs[:0])
		for _, e := range evs {
			select {
			case d.events <- e:
			case <-d.done:
				return
			}
		}
	}
}

// Info tells which deck this is.
func (d *Deck) Info() Info { return d.info }

// Events gives the input events in order. It never drops an event. It
// closes on a read error or on Close.
func (d *Deck) Events() <-chan Event { return d.events }

// Err tells why Events closed: nil after Close.
func (d *Deck) Err() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.err
}

// Close closes the deck. It does not clear the screens. It waits for the
// read loop to end, so Events is closed when Close returns. A second
// Close does nothing.
func (d *Deck) Close() error {
	d.once.Do(func() {
		close(d.done)
		d.wmu.Lock()
		d.closed = true
		d.wmu.Unlock()
		d.closeErr = d.t.Close()
		<-d.loopDone
	})
	return d.closeErr
}

// locked runs f under the write lock, if the deck is not closed. So the
// reports of two calls never mix, and none goes after Close.
func (d *Deck) locked(f func() error) error {
	d.wmu.Lock()
	defer d.wmu.Unlock()
	if d.closed {
		return ErrClosed
	}
	return f()
}

// write sends output reports, all or until the first error.
func (d *Deck) write(reports [][]byte) error {
	return d.locked(func() error {
		for _, r := range reports {
			if err := d.t.Write(r); err != nil {
				return err
			}
		}
		return nil
	})
}

// setFeature sends feature reports, in the same order as the writes.
func (d *Deck) setFeature(reports ...[]byte) error {
	return d.locked(func() error {
		for _, r := range reports {
			if err := d.t.SetFeature(r); err != nil {
				return err
			}
		}
		return nil
	})
}

// SetKeyJPEG shows a JPEG of KeySize x KeySize on a key. The deck shows
// the image as it is: no flip, no turn.
func (d *Deck) SetKeyJPEG(key int, jpeg []byte) error {
	rs, err := keyReports(d.info.Model, key, jpeg)
	if err != nil {
		return err
	}
	return d.write(rs)
}

// SetStripJPEG shows a JPEG in a region of the LCD strip. The JPEG must
// have the size of r, and r must be inside the strip.
func (d *Deck) SetStripJPEG(r image.Rectangle, jpeg []byte) error {
	rs, err := stripReports(d.info.Model, r, jpeg)
	if err != nil {
		return err
	}
	return d.write(rs)
}

// FillKey fills a key with one colour.
func (d *Deck) FillKey(key int, c color.RGBA) error {
	r, err := fillKeyReport(d.info.Model, key, c)
	if err != nil {
		return err
	}
	return d.setFeature(r)
}

// FillKeys fills all keys with one colour, in one feature report.
func (d *Deck) FillKeys(c color.RGBA) error {
	return d.setFeature(fillKeysReport(c))
}

// FillStrip fills the LCD strip with one colour. It sends a JPEG of one
// colour, as clearPanel of @elgato-stream-deck/core does.
func (d *Deck) FillStrip(c color.RGBA) error {
	b, err := solidJPEG(d.info.Model.Strip, c)
	if err != nil {
		return err
	}
	return d.SetStripJPEG(image.Rectangle{Max: d.info.Model.Strip}, b)
}

// Clear makes the keys and the strip black, as clearPanel of
// @elgato-stream-deck/core does: first the keys, then the strip.
func (d *Deck) Clear() error {
	if err := d.FillKeys(color.RGBA{A: 255}); err != nil {
		return err
	}
	return d.FillStrip(color.RGBA{A: 255})
}

// SetBrightness sets the brightness, 0..100.
func (d *Deck) SetBrightness(percent int) error {
	r, err := brightnessReport(percent)
	if err != nil {
		return err
	}
	return d.setFeature(r)
}

// ShowLogo shows the Elgato logo on the keys.
func (d *Deck) ShowLogo() error { return d.setFeature(logoReport()) }

// SetSleep sets the time without input after which the deck goes dark,
// in whole seconds. 0 turns sleep off.
func (d *Deck) SetSleep(t time.Duration) error {
	r, err := sleepReport(int(t / time.Second))
	if err != nil {
		return err
	}
	return d.setFeature(r)
}

// Firmware gives the firmware version (AP2).
func (d *Deck) Firmware() (string, error) {
	return d.getString(reportVersion, 6)
}

// Serial gives the serial number that the deck tells.
func (d *Deck) Serial() (string, error) {
	return d.getString(reportSerial, 2)
}

func (d *Deck) getString(id byte, from int) (string, error) {
	var r []byte
	if err := d.locked(func() (err error) {
		r, err = d.t.GetFeature(id)
		return err
	}); err != nil {
		return "", err
	}
	return parseString(r, from)
}

// solidJPEG encodes an image of one colour with image/jpeg. Its 4:2:0
// sampling does not change an image of one colour.
func solidJPEG(size image.Point, c color.RGBA) ([]byte, error) {
	img := image.NewRGBA(image.Rectangle{Max: size})
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, 255
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 100}); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
