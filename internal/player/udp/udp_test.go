package udp

import (
	"bytes"
	"errors"
	"net"
	"testing"

	"github.com/danielbodart/tally/internal/player/link"
)

func TestOnePlayer(t *testing.T) {
	c, err := Listen("127.0.0.1:0", "", false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = c.Close()
		if _, ok := <-c.Receive(); ok {
			t.Error("a frame that must not come")
		}
	}()
	dial := func() *net.UDPConn {
		conn, err := net.DialUDP("udp", nil, net.UDPAddrFromAddrPort(c.Addr()))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	a, b := dial(), dial()
	write := func(conn *net.UDPConn, f []byte) {
		t.Helper()
		if _, err := conn.Write(f); err != nil {
			t.Fatal(err)
		}
	}
	expect := func(want []byte) {
		t.Helper()
		if got := <-c.Receive(); !bytes.Equal(got.Bytes, want) {
			t.Fatalf("% x, want % x", got.Bytes, want)
		}
	}
	reads := func(conn *net.UDPConn, want []byte) {
		t.Helper()
		if err := c.Send(want); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 100)
		n, err := conn.Read(buf)
		if err != nil || !bytes.Equal(buf[:n], want) {
			t.Fatalf("% x, %v; want % x", buf[:n], err, want)
		}
	}

	if err := c.Send([]byte{1}); !errors.Is(err, ErrNoPlayer) {
		t.Errorf("error %v with no player", err)
	}
	full := bytes.Repeat([]byte{7}, link.MaxFrame)
	write(a, []byte{1})
	expect([]byte{1})
	reads(a, []byte{1})
	write(a, nil)
	write(a, append(full, 0))
	write(a, make([]byte, 200))
	write(a, full)
	expect(full)
	write(b, []byte{2}) // the player now
	expect([]byte{2})
	reads(b, []byte{2})
}

func TestCall(t *testing.T) {
	player, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = player.Close() }()
	c, err := Listen("127.0.0.1:0", player.LocalAddr().String(), true)
	if err != nil {
		t.Fatal(err)
	}
	var buf [10]byte
	n, from, err := player.ReadFromUDPAddrPort(buf[:])
	if err != nil || from != c.Addr() || n != 1 {
		t.Fatalf("a call of %d bytes from %v, %v; want %v", n, from, err, c.Addr())
	}
	// A frame from another address does not come.
	other, err := net.DialUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 2)}, net.UDPAddrFromAddrPort(c.Addr()))
	if err != nil {
		t.Skip("no second address of this computer: ", err)
	}
	defer func() { _ = other.Close() }()
	_, _ = other.Write([]byte{1})
	_, _ = player.WriteToUDPAddrPort([]byte{2}, c.Addr())
	if got := <-c.Receive(); !bytes.Equal(got.Bytes, []byte{2}) || got.Cable != player.LocalAddr().String() {
		t.Errorf("%v, want the frame of the player", got)
	}
	_ = c.Close()
	for range c.Receive() {
	}
}
