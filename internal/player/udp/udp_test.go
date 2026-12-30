package udp

import (
	"bytes"
	"errors"
	"net"
	"testing"

	"github.com/danielbodart/tally/internal/player/wire"
)

func TestOnePlayer(t *testing.T) {
	c, err := Listen("127.0.0.1:0")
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
	hello := func(session byte) []byte { return wire.Encode(session, wire.Hello{Version: wire.Version}) }
	key := func(session byte) []byte { return wire.Encode(session, wire.Event{Seq: 1}) }
	expect := func(want []byte) {
		t.Helper()
		if got := <-c.Receive(); !bytes.Equal(got, want) {
			t.Fatalf("% x, want % x", got, want)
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

	if err := c.Send(key(0)); !errors.Is(err, ErrNoPlayer) {
		t.Errorf("error %v with no player", err)
	}
	write(a, key(1)) // no Hello yet
	write(a, hello(1))
	expect(hello(1))
	reads(a, []byte{1})
	write(b, key(2)) // not the player
	write(a, append(hello(1), 0))
	write(a, []byte("TPS1"))
	write(a, make([]byte, 200))
	write(a, key(1))
	expect(key(1))
	write(b, hello(2)) // the player now
	expect(hello(2))
	reads(b, []byte{2})
	write(a, key(1))
	write(b, key(2))
	expect(key(2))
}
