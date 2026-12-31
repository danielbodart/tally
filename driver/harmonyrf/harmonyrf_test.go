package harmonyrf

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/driver/harmonyrf/harmonyrftest"
)

func rig(t *testing.T, a harmonyrftest.Air, paired bool, f func(r *harmonyrftest.Radio, d *Dongle)) {
	synctest.Test(t, func(t *testing.T) {
		r := harmonyrftest.New(a, paired)
		defer r.Stop()
		d, err := Start(r.Dongle(), clock.Real())
		if err != nil {
			t.Fatal(err)
		}
		defer d.Close()
		f(r, d)
	})
}

// up gives the frame n as the program on the remote writes it.
func up(n int) []byte {
	b := make([]byte, 32)
	b[0], b[1], b[2], b[3], b[4] = 0x20, 0x21, 0x12, 1, 0x50
	binary.LittleEndian.PutUint16(b[5:], uint16(n))
	return b
}

func down(n int) (f [FrameSize]byte) {
	binary.LittleEndian.PutUint16(f[:], uint16(n))
	return f
}

// took reads the frames that the remote got.
func took(e *harmonyrftest.End, out *[]int) {
	for {
		b, err := e.Read()
		if err != nil {
			return
		}
		if b[2] == 0x13 {
			*out = append(*out, int(binary.LittleEndian.Uint16(b[4:])))
		}
	}
}

func TestADownlinkNeedsAnUplink(t *testing.T) {
	rig(t, harmonyrftest.Usual(), true, func(r *harmonyrftest.Radio, d *Dongle) {
		e := r.Remote()
		var got []int
		go took(e, &got)
		for n := range 3 {
			if err := d.Send(1, down(n)); err != nil {
				t.Fatal(err)
			}
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if len(got) != 0 {
			t.Fatalf("the remote was silent, and got %v", got)
		}
		_ = e.Write(up(5))
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if f := <-d.Frames(); f.Slot != 1 || f.Data[1] != 5 || len(got) != 1 || got[0] != 0 {
			t.Fatalf("frame %+v, and the remote got %v", f, got)
		}
		_ = e.Write([]byte{0x20, 0x30, 0, 0, 0, 0, 0}) // the transfer mode
		time.Sleep(time.Second)
		synctest.Wait()
		if len(got) != 3 {
			t.Fatalf("the remote got %v", got)
		}
		if s := d.Stats(); s.Fetched != 3 || s.Sent != 3 || s.Received != 1 {
			t.Errorf("%+v", s)
		}
	})
}

func TestAnOldFrameIsDropped(t *testing.T) {
	rig(t, harmonyrftest.Usual(), true, func(r *harmonyrftest.Radio, d *Dongle) {
		e := r.Remote()
		var got []int
		go took(e, &got)
		for n := range queued + window {
			for d.Send(1, down(n)) != nil {
				t.Fatal("no room for", n)
			}
			time.Sleep(time.Millisecond)
		}
		if err := d.Send(1, down(100)); !errors.Is(err, ErrFull) {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if err := d.Send(1, down(200)); err != nil {
			t.Fatal(err)
		}
		_ = e.Write([]byte{0x20, 0x30, 0, 0, 0, 0, 0})
		time.Sleep(2 * time.Second)
		synctest.Wait()
		// The dongle cannot forget the ones that it has.
		if len(got) != window || got[window-1] != window-1 || d.Stats().Stale != queued+1 {
			t.Fatalf("%v, %+v", got, d.Stats())
		}
	})
}

// A report of the dongle that gets lost must not stop the frames.
func TestALostReportOfTheDongle(t *testing.T) {
	rig(t, harmonyrftest.Usual(), true, func(r *harmonyrftest.Radio, d *Dongle) {
		d.mu.Lock()
		d.slots[1].inside = window
		d.mu.Unlock()
		e := r.Remote()
		var got []int
		go took(e, &got)
		for n := range 3 * window {
			_ = e.Write(up(n))
			_ = d.Send(1, down(n))
			time.Sleep(20 * time.Millisecond)
		}
		synctest.Wait()
		if len(got) == 0 {
			t.Fatal("nothing comes")
		}
	})
}

func TestPair(t *testing.T) {
	rig(t, harmonyrftest.Usual(), false, func(r *harmonyrftest.Radio, d *Dongle) {
		if _, err := d.Pair(5 * time.Second); !errors.Is(err, ErrNotPaired) {
			t.Fatal(err)
		}
		if a, err := d.Address(); err != nil || a != harmonyrftest.Address {
			t.Fatal(a, err)
		}
		e := r.Remote()
		_ = e.Write([]byte{0x10, 0xff, 0x80, 0xb2, 1, 1, 0})
		slot, err := d.Pair(30 * time.Second)
		if err != nil || slot != 1 {
			t.Fatal(slot, err)
		}
		all, err := d.Remotes()
		if err != nil || len(all) != 1 || all[0] != (Remote{1, harmonyrftest.Serial, "Juniper"}) {
			t.Fatal(all, err)
		}
		if err := d.Unpair(1); err != nil {
			t.Fatal(err)
		}
		if all, _ = d.Remotes(); len(all) != 0 {
			t.Fatal(all)
		}
	})
}

func TestStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := harmonyrftest.New(harmonyrftest.Usual(), true)
		defer r.Stop()
		r.SetVersion(3)
		if _, err := Start(r.Dongle(), clock.Real()); err == nil {
			t.Fatal("another radio starts")
		}
		if _, err := Start(silent{r.Dongle()}, clock.Real()); !errors.Is(err, ErrNoAnswer) {
			t.Fatal(err)
		}
		r.SetVersion(radioVersion)
		p := r.Dongle()
		d, err := Start(p, clock.Real())
		if err != nil {
			t.Fatal(err)
		}
		p.Close() // somebody pulls it out
		if _, ok := <-d.Frames(); ok || d.Err() == nil || d.Send(1, down(0)) == nil {
			t.Fatal("the dongle did not end:", d.Err())
		}
	})
}

type silent struct{ *harmonyrftest.End }

func (silent) Write([]byte) error { return nil }

func TestFind(t *testing.T) {
	sys := t.TempDir()
	device := func(class, name, at, uevent string) {
		dir := filepath.Join(sys, "devices", at)
		if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "uevent"), []byte(uevent), 0o644),
			os.MkdirAll(filepath.Join(sys, "class", class, name), 0o755),
			os.Symlink(dir, filepath.Join(sys, "class", class, name, "device"))); err != nil {
			t.Fatal(err)
		}
	}
	const id = "DRIVER=hid-generic\nHID_ID=0003:0000CAFE:00004012\nHID_NAME=Harmony-NG\n"
	device("hidraw", "hidraw10", "1-4/1-4:1.0/0003:CAFE:4012.0009", id)
	device("hidraw", "hidraw9", "1-3/1-3:1.0/0003:CAFE:4012.0001", id)
	device("hidraw", "hidraw1", "1-2/1-2:1.0/0003:1038:1850.0001", "HID_ID=0003:00001038:00001850\n")
	device("tty", "ttyACM0", "1-7/1-7:1.0", "")
	device("tty", "ttyACM10", "1-3/1-3:1.3", "")
	device("tty", "ttyACM9", "1-3/1-3:1.1", "")
	got := find(sys, "/dev")
	if len(got) != 2 || got[0] != (Node{"/dev/hidraw9", "/dev/ttyACM9"}) || got[1] != (Node{Path: "/dev/hidraw10"}) {
		t.Fatalf("%+v", got)
	}
	if v, ok := firmwareOf("PROTO: x\r\nharmony-ng-rf-dongle 1.4.0 (debug commands)\r\n"); !ok || v != "1.4.0 (debug commands)" {
		t.Error(v, ok)
	}
	if _, ok := firmwareOf("harmony-ng-rf-dongle 1.4"); ok {
		t.Error("half a line is a version")
	}
}
