package streamdeck

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// List gives the Elgato decks on the system, from /sys/class/hidraw. Only
// a deck with Model.Supported can open.
func List() ([]Info, error) {
	return listHidraw(os.DirFS("/sys/class/hidraw"), "/dev")
}

// Open opens a deck for this process only (an exclusive flock). It gives
// ErrBusy when another process holds the lock.
func Open(path string) (*Deck, error) {
	found, err := List()
	if err != nil {
		return nil, err
	}
	var info Info
	for _, i := range found {
		if i.Path == path {
			info = i
		}
	}
	if info.Path == "" {
		return nil, fmt.Errorf("streamdeck: %s is not a Stream Deck", path)
	}
	if !info.Model.Supported() {
		return nil, fmt.Errorf("streamdeck: %s is not supported", modelName(info.Model))
	}
	t, err := OpenHidraw(path)
	if err != nil {
		return nil, err
	}
	d, err := New(t, info)
	if err != nil {
		t.Close()
		return nil, err
	}
	return d, nil
}

// Hidraw is the Linux Transport on a /dev/hidraw node. Go's poller
// watches the node, so Close makes a blocked Read return. An unplug makes
// Read give an error (EIO or ENODEV).
type Hidraw struct {
	f *os.File
}

// OpenHidraw opens a hidraw node for read and write, with an exclusive
// flock.
func OpenHidraw(path string) (*Hidraw, error) {
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	rc, err := f.SyscallConn()
	if err != nil {
		f.Close()
		return nil, err
	}
	var lockErr error
	if err := rc.Control(func(fd uintptr) {
		lockErr = syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB)
	}); err != nil {
		f.Close()
		return nil, err
	}
	if lockErr != nil {
		f.Close()
		if errors.Is(lockErr, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%w: %s", ErrBusy, path)
		}
		return nil, &os.PathError{Op: "flock", Path: path, Err: lockErr}
	}
	return &Hidraw{f: f}, nil
}

// Read gives the next input report, with its report ID first.
func (h *Hidraw) Read() ([]byte, error) {
	b := make([]byte, ReportSize)
	n, err := h.f.Read(b)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, fmt.Errorf("streamdeck: read of 0 bytes from %s", h.f.Name())
	}
	return b[:n], nil
}

// Write sends one output report.
func (h *Hidraw) Write(report []byte) error {
	n, err := h.f.Write(report)
	if err == nil && n != len(report) {
		err = fmt.Errorf("streamdeck: wrote %d of %d bytes to %s", n, len(report), h.f.Name())
	}
	return err
}

// GetFeature gets a feature report of up to 32 bytes.
func (h *Hidraw) GetFeature(id byte) ([]byte, error) {
	b := make([]byte, featureReportSize)
	b[0] = id
	n, err := h.ioctl(hidiocGFeature(len(b)), b)
	if err != nil {
		return nil, &os.PathError{Op: "HIDIOCGFEATURE", Path: h.f.Name(), Err: err}
	}
	if n > len(b) {
		n = len(b)
	}
	return b[:n], nil
}

// SetFeature sends a feature report.
func (h *Hidraw) SetFeature(report []byte) error {
	if len(report) == 0 {
		return fmt.Errorf("streamdeck: empty feature report")
	}
	if _, err := h.ioctl(hidiocSFeature(len(report)), report); err != nil {
		return &os.PathError{Op: "HIDIOCSFEATURE", Path: h.f.Name(), Err: err}
	}
	return nil
}

// Close closes the node. A blocked Read returns.
func (h *Hidraw) Close() error { return h.f.Close() }

func (h *Hidraw) ioctl(req uintptr, b []byte) (int, error) {
	rc, err := h.f.SyscallConn()
	if err != nil {
		return 0, err
	}
	var n uintptr
	var errno syscall.Errno
	if err := rc.Control(func(fd uintptr) {
		n, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&b[0])))
	}); err != nil {
		return 0, err
	}
	if errno != 0 {
		return 0, errno
	}
	return int(n), nil
}

// The ioctls of linux/hidraw.h: HIDIOCSFEATURE(len) and
// HIDIOCGFEATURE(len) are _IOC(_IOC_WRITE|_IOC_READ, 'H', 0x06 or 0x07,
// len).
func hidiocSFeature(n int) uintptr { return ioc(iocRead|iocWrite, 'H', 0x06, n) }
func hidiocGFeature(n int) uintptr { return ioc(iocRead|iocWrite, 'H', 0x07, n) }

func ioc(dir, typ, nr uintptr, size int) uintptr {
	return dir<<iocDirShift | uintptr(size)<<iocSizeShift | typ<<8 | nr
}
