//go:build !linux

package udp

import (
	"net"
	"net/netip"
)

func arrivals(*net.UDPConn) error { return nil }

// adapter does no check on this system: only the address of the player counts.
type adapter struct{ address netip.Addr }

func (*adapter) right([]byte) bool { return true }
