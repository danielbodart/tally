package harmonyrf

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

// A pseudo-terminal takes the place of the console.
func TestFirmware(t *testing.T) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skip(err)
	}
	defer m.Close()
	var number, unlock uint32
	for req, v := range map[uintptr]*uint32{syscall.TIOCSPTLCK: &unlock, syscall.TIOCGPTN: &number} {
		if err := control(m, func(fd uintptr) { _, _, _ = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(v))) }); err != nil {
			t.Fatal(err)
		}
	}
	go func() {
		b := make([]byte, 64)
		for {
			n, err := m.Read(b)
			if err != nil {
				return
			}
			if strings.Contains(string(b[:n]), "v") {
				_, _ = m.WriteString("PROTO: INIT OK\r\nharmony-ng-rf-dongle 1.4.0\r\n")
			}
		}
	}()
	if v, err := Firmware("/dev/pts/" + strconv.Itoa(int(number))); err != nil || v != "1.4.0" {
		t.Errorf("%q, %v", v, err)
	}
}

func TestOpen(t *testing.T) {
	dir := t.TempDir()
	if _, err := Open(filepath.Join(dir, "hidraw9")); !errors.Is(err, ErrNotFound) {
		t.Error(err)
	}
	node := filepath.Join(dir, "node")
	if err := os.WriteFile(node, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Open(node)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(node); !errors.Is(err, ErrBusy) {
		t.Error(err)
	}
	p.Close()
	l, err := net.Listen("unixpacket", filepath.Join(dir, "sim"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if p, err = Open(filepath.Join(dir, "sim")); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"one", "two"} {
		if err := p.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	b := make([]byte, 64)
	if n, err := c.Read(b); err != nil || string(b[:n]) != "one" {
		t.Errorf("%q, %v", b[:n], err)
	}
	c.Close()
	if _, err := p.Read(); err == nil {
		t.Error("the end is no error")
	}
}
