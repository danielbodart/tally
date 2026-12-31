package udp

import (
	"encoding/binary"
	"net"
	"net/netip"
	"syscall"
	"time"
)

// arrivals makes Linux tell the network adapter that each frame came in on.
// It does not bind the socket to the adapter: the adapter of the cable goes
// and comes back as another one when the remote starts again.
func arrivals(conn *net.UDPConn) error {
	raw, err := conn.SyscallConn()
	if err != nil {
		return err
	}
	var set error
	if err := raw.Control(func(fd uintptr) {
		set = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_PKTINFO, 1)
	}); err != nil {
		return err
	}
	return set
}

// adapter tells if a frame came in on the adapter that has an address. Linux
// takes a frame for any of its addresses on each adapter.
type adapter struct {
	address netip.Addr
	last    uint32
	ok      bool
	until   time.Time // look again then
}

func (a *adapter) right(control []byte) bool {
	if a.address.IsUnspecified() {
		return true // the config asks for all of them
	}
	messages, err := syscall.ParseSocketControlMessage(control)
	if err != nil {
		return false
	}
	for _, m := range messages {
		if m.Header.Level != syscall.IPPROTO_IP || m.Header.Type != syscall.IP_PKTINFO || len(m.Data) < 4 {
			continue
		}
		index := binary.NativeEndian.Uint32(m.Data)
		if now := time.Now(); index != a.last || now.After(a.until) {
			a.last, a.ok, a.until = index, a.has(int(index)), now.Add(time.Second)
		}
		return a.ok
	}
	return false
}

func (a *adapter) has(index int) bool {
	i, err := net.InterfaceByIndex(index)
	if err != nil {
		return false
	}
	addresses, err := i.Addrs()
	if err != nil {
		return false
	}
	for _, x := range addresses {
		if p, err := netip.ParsePrefix(x.String()); err == nil && (p.Addr() == a.address || p.Addr().IsLoopback() && a.address.IsLoopback()) {
			return true
		}
	}
	return false
}
