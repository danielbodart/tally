package radio

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/driver/harmonyrf"
	"github.com/danielbodart/tally/driver/harmonyrf/harmonyrftest"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/playertest"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/wire"
)

func TestFrames(t *testing.T) {
	f, err := os.Open("testdata/radio.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	n := 0
	for sc := bufio.NewScanner(f); sc.Scan(); {
		a, b, _ := strings.Cut(sc.Text(), " ")
		if a == "#" {
			continue
		}
		frame, err1 := hex.DecodeString(a)
		raw, err2 := hex.DecodeString(b)
		if err := errors.Join(err1, err2); err != nil || len(raw) != harmonyrf.FrameSize {
			t.Fatal(err, len(raw))
		}
		n++
		if got, err := pack(frame, false); err != nil || !bytes.Equal(got[:], raw) {
			t.Errorf("pack %x: %x, %v", frame, got, err)
		}
		if got, tool := unpack([harmonyrf.FrameSize]byte(raw)); tool || !bytes.Equal(got, frame) {
			t.Errorf("unpack %x: %x, %v", raw, got, tool)
		}
	}
	if n != 3 {
		t.Errorf("%d examples", n)
	}
	if _, err := pack(make([]byte, MaxFrame+1), false); !errors.Is(err, ErrTooLong) {
		t.Error(err)
	}
	if MaxFrame < link.MaxFrame {
		t.Error("a frame of the session does not fit")
	}
	raw, _ := pack(request(opCount, 0x0201), true)
	if f, tool := unpack(raw); !tool || !bytes.Equal(f, []byte{opCount, 1, 2}) {
		t.Errorf("a request is %x, %v", f, tool)
	}
	for _, raw := range [][harmonyrf.FrameSize]byte{{0: 0x53}, {0: 0x58, 27: 27}, {}} {
		if got, _ := unpack(raw); got != nil {
			t.Errorf("%x is a frame: %x", raw, got)
		}
	}
}

// upFrame is a frame as the program on the remote writes it.
func upFrame(t *testing.T, m wire.Message) []byte {
	t.Helper()
	raw, err := pack(wire.Encode(5, m), false)
	if err != nil {
		t.Fatal(err)
	}
	return append([]byte{0x20, 0x21, 0x12, 1}, raw[:]...)
}

func got(c secure.Below) wire.Message {
	select {
	case f := <-c.Receive():
		_, m, _ := wire.Decode(f.Bytes)
		return m
	case <-time.After(time.Second):
		return nil
	}
}

// The carrier finds a dongle that comes later, and one that comes again.
func TestCarrier(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := harmonyrftest.New(harmonyrftest.Usual(), true)
		defer r.Stop()
		var port *harmonyrftest.End
		tries, lines := 0, 0
		c := Listen(func() (harmonyrf.Port, error) {
			if tries++; tries < 4 {
				return nil, harmonyrf.ErrNotFound
			}
			port = r.Dongle()
			return port, nil
		}, clock.Real(), func(string) { lines++ })
		defer c.Close()
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if lines != 2 {
			t.Errorf("%d lines, want one for no dongle and one for the dongle", lines)
		}
		if err := c.Send([]byte{1}); !errors.Is(err, ErrNoRemote) {
			t.Error(err)
		}
		var acks atomic.Int32
		for round := range int32(2) {
			e := r.Remote()
			go func() {
				for b, err := e.Read(); err == nil; b, err = e.Read() {
					if b[2] == 0x13 && b[5] == byte(wire.TypeAck) && b[7] == 9 {
						acks.Add(1)
					}
				}
			}()
			_ = e.Write(upFrame(t, wire.Hello{Version: wire.Version}))
			if _, ok := got(c).(wire.Hello); !ok {
				t.Fatal("no Hello")
			}
			if err := c.Send(wire.Encode(1, wire.Ack{Next: 9})); err != nil {
				t.Fatal(err)
			}
			time.Sleep(10 * time.Millisecond) // the Ack goes with the answer to the next frame
			_ = e.Write(upFrame(t, wire.Want{ID: 1, Count: 1}))
			time.Sleep(time.Second)
			if n := acks.Load(); n != round+1 {
				t.Fatalf("round %d: %d Acks", round, n)
			}
			if _, ok := got(c).(wire.Want); !ok {
				t.Fatal("no Want")
			}
			synctest.Wait()
			_ = port.Close()
			_ = e.Close()
			time.Sleep(5 * time.Second)
		}
	})
}

// way is the cable or the radio of a test. It keeps what tally sends.
type way struct {
	in    chan secure.Frame
	cable string
	out   [][]byte
	cut   bool // what tally sends gets lost
}

func newWay(cable string) *way { return &way{in: make(chan secure.Frame), cable: cable} }

func (w *way) Send(b []byte) error {
	if w.cut {
		return errors.New("the cable is out")
	}
	w.out = append(w.out, b)
	return nil
}
func (w *way) Receive() <-chan secure.Frame { return w.in }
func (w *way) Close() error                 { return nil }

// come is some frames of the remote.
func (w *way) come(frames ...[]byte) {
	for _, b := range frames {
		w.in <- secure.Frame{Bytes: b, Cable: w.cable, Reply: w.Send}
	}
	synctest.Wait()
}

func TestTheCableIsTheFirstChoice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cable, air := newWay("the cable"), newWay("")
		tries := 0
		b := NewBoth(func() (secure.Below, error) {
			if tries++; tries < 3 {
				return nil, errors.New("no cable")
			}
			return cable, nil
		}, air, clock.Real())
		defer b.Close()
		send := func(wantCable, wantAir int) {
			t.Helper()
			synctest.Wait()
			cable.out, air.out = nil, nil
			if err := b.Send([]byte{1}); err != nil || len(cable.out) != wantCable || len(air.out) != wantAir {
				t.Fatalf("%d over the cable and %d over the radio, want %d and %d", len(cable.out), len(air.out), wantCable, wantAir)
			}
		}
		air.come([]byte{1})
		send(0, 1)
		time.Sleep(5 * time.Second)
		send(0, 1) // the cable is there, but the remote does not use it
		cable.come([]byte{2})
		send(1, 0)
		air.come([]byte{3}) // the cable can be out now, or this one is late
		send(1, 1)
		cable.come([]byte{4})
		send(1, 0)
		time.Sleep(3 * time.Second)
		send(0, 1)
		for n, want := range []string{"", "the cable", "", "the cable"} {
			if f := <-b.Receive(); f.Bytes[0] != byte(n+1) || f.Cable != want {
				t.Errorf("frame %d on %q, want %d on %q", f.Bytes[0], f.Cable, n+1, want)
			}
		}
	})
}

// A radio never gives a key and never starts a pairing, also when the
// cable is there, and when it goes in the middle of a pairing.
func TestTheRadioNeverGivesAKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cable, air, store := newWay("the cable"), newWay(""), &playertest.Memory{}
		b := NewBoth(func() (secure.Below, error) { return cable, nil }, air, clock.Real())
		c := secure.New(b, store, clock.Real(), func(string) {})
		defer c.Close()
		go func() {
			for range c.Receive() {
			}
		}()
		stranger := secure.Open(secure.Key{}).Frames
		air.come(stranger...)
		cable.cut = true
		cable.come(stranger...) // the Pair gets lost
		air.come(stranger...)
		cable.cut = false
		cable.come(stranger...)
		if len(cable.out) != 2 {
			t.Fatalf("%d frames over the cable, want the Pair", len(cable.out))
		}
		pairing := secure.NewPairing()
		pairing.Paired(cable.out[0])
		key, ok := pairing.Paired(cable.out[1])
		if !ok {
			t.Fatalf("% x is no Pair", cable.out)
		}
		// The remote has the key, but the cable goes before it used it.
		air.come(secure.Open(key).Frames...)
		air.come(stranger...)
		if len(air.out) != 0 || store.Key != nil {
			t.Fatalf("the radio got % x, and tally keeps %v", air.out, store.Key)
		}
		cable.come(secure.Open(key).Frames...)
		if store.Key == nil || *store.Key != key {
			t.Fatal("the cable did not end the pairing")
		}
		// Now the radio has a link, and still no key.
		o := secure.Open(key)
		air.come(o.Frames...)
		air.come(stranger...)
		if len(air.out) != 2 {
			t.Fatalf("%d frames over the radio, want the Accept", len(air.out))
		}
		o.Accepted(air.out[0])
		if _, _, ok := o.Accepted(air.out[1]); !ok {
			t.Errorf("% x is no Accept", air.out)
		}
	})
}
