package harmonyrf

import (
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"time"
	"unsafe"
)

// List gives the dongles in the USB ports.
func List() []Node { return find("/sys", "/dev") }

// Open opens the port of a dongle: a hidraw node, or a Unix socket that
// keeps the packets apart, for a simulated dongle. With "", it opens the
// first dongle that is there.
func Open(path string) (Port, error) {
	if path == "" {
		all := List()
		if len(all) == 0 {
			return nil, ErrNotFound
		}
		path = all[0].Path
	}
	if i, err := os.Stat(path); err == nil && i.Mode()&os.ModeSocket != 0 {
		c, err := net.Dial("unixpacket", path)
		if err != nil {
			return nil, err
		}
		return port{c}, nil
	}
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_CLOEXEC, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if errors.Is(err, os.ErrPermission) {
		return nil, fmt.Errorf("harmonyrf: this user may not open %s: a udev rule is necessary (docs/harmony-remote.md): %w", path, err)
	}
	if err != nil {
		return nil, err
	}
	if err := lock(f); err != nil {
		f.Close()
		return nil, err
	}
	return port{f}, nil
}

func lock(f *os.File) error {
	var locked error
	err := control(f, func(fd uintptr) { locked = syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB) })
	if errors.Is(locked, syscall.EWOULDBLOCK) {
		return ErrBusy
	}
	return errors.Join(err, locked)
}

func control(f *os.File, do func(fd uintptr)) error {
	c, err := f.SyscallConn()
	if err != nil {
		return err
	}
	return c.Control(do)
}

type file interface {
	Read([]byte) (int, error)
	Write([]byte) (int, error)
	Close() error
}

type port struct{ f file }

func (p port) Read() ([]byte, error) {
	b := make([]byte, 64)
	n, err := p.f.Read(b)
	if err == nil && n == 0 {
		err = net.ErrClosed
	}
	return b[:n], err
}

func (p port) Write(report []byte) error {
	_, err := p.f.Write(report)
	return err
}

func (p port) Close() error { return p.f.Close() }

// Firmware asks the console of a dongle for the version of its firmware.
// The reports have only the version of the radio, which is always the same.
func Firmware(console string) (string, error) {
	f, err := os.OpenFile(console, os.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := raw(f); err != nil {
		return "", err
	}
	if err := f.SetDeadline(time.Now().Add(time.Second)); err != nil {
		return "", err
	}
	if _, err := f.Write([]byte("v\r\n")); err != nil {
		return "", err
	}
	answer, b := "", make([]byte, 256)
	for {
		n, err := f.Read(b)
		answer += string(b[:n])
		if v, ok := firmwareOf(answer); ok {
			return v, nil
		}
		if err != nil {
			return "", fmt.Errorf("harmonyrf: no version from %s: %w", console, err)
		}
	}
}

// raw stops the terminal from changing the bytes or sending them back.
func raw(f *os.File) error {
	var t syscall.Termios
	var errno syscall.Errno
	ioctl := func(req uintptr) {
		if err := control(f, func(fd uintptr) {
			_, _, errno = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&t)))
		}); err != nil {
			errno = syscall.EBADF
		}
	}
	if ioctl(syscall.TCGETS); errno != 0 {
		return errno
	}
	t.Iflag, t.Oflag, t.Lflag = 0, 0, 0
	t.Cc[syscall.VMIN], t.Cc[syscall.VTIME] = 1, 0
	if ioctl(syscall.TCSETS); errno != 0 {
		return errno
	}
	return nil
}
