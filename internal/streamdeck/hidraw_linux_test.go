package streamdeck

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
)

func TestIoctlNumbers(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" && runtime.GOARCH != "386" && runtime.GOARCH != "arm" {
		t.Skip("the numbers below are of the generic layout")
	}
	// From linux/hidraw.h with len 32, as the C compiler gives them.
	if got := hidiocGFeature(32); got != 0xc0204807 {
		t.Errorf("HIDIOCGFEATURE(32) = %#x", got)
	}
	if got := hidiocSFeature(6); got != 0xc0064806 {
		t.Errorf("HIDIOCSFEATURE(6) = %#x", got)
	}
}

// A second open of a node that is open gives ErrBusy. A plain file
// takes the place of a hidraw node: flock works the same.
func TestOpenHidrawBusy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hidraw0")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	h, err := OpenHidraw(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenHidraw(path); !errors.Is(err, ErrBusy) {
		t.Errorf("second open: %v, want ErrBusy", err)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	h, err = OpenHidraw(path)
	if err != nil {
		t.Fatalf("open after Close: %v", err)
	}
	h.Close()
}

// Close makes a blocked Read return. A FIFO takes the place of a hidraw
// node: the poller watches both.
func TestHidrawCloseEndsRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fifo")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skip("no FIFO:", err)
	}
	h, err := OpenHidraw(path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		_, err := h.Read()
		done <- err
	}()
	// Write one report through the FIFO first, to know that Read runs.
	w, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if _, err := w.Write([]byte{0x01, 0x00}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("first Read: %v", err)
	}
	go func() {
		_, err := h.Read()
		done <- err
	}()
	h.Close()
	if err := <-done; err == nil {
		t.Error("Read after Close gave no error")
	}
}

func TestOpenUnknownPath(t *testing.T) {
	if _, err := Open("/dev/not-a-deck"); err == nil {
		t.Error("no error")
	}
}
