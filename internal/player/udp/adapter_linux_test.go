package udp

import (
	"net"
	"net/netip"
	"testing"
)

// Linux takes a frame for the address of the cable on each adapter. This one
// comes in on the loopback adapter, which has only the first address.
func TestOnlyTheAdapterOfTheAddress(t *testing.T) {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if err := arrivals(conn); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.WriteTo([]byte{1}, conn.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	var b, control [64]byte
	_, n, _, _, err := conn.ReadMsgUDPAddrPort(b[:], control[:])
	if err != nil {
		t.Fatal(err)
	}
	for address, want := range map[string]bool{"127.0.0.1": true, "192.0.2.2": false, "0.0.0.0": true} {
		a := adapter{address: netip.MustParseAddr(address)}
		if got := a.right(control[:n]); got != want {
			t.Errorf("%s: %v, want %v", address, got, want)
		}
		if address != "0.0.0.0" && a.right(nil) {
			t.Errorf("%s: a frame with no adapter counts", address)
		}
	}
}
