// Package udp carries the frames of a player over the network of its USB
// cable. The address of tally is fixed, and the player speaks first: tally
// answers to the address of the newest Hello. There is only one player.
//
// The frames have no secret and no check of who sends them. So listen only
// on the address of the cable.
package udp

import (
	"errors"
	"net"
	"net/netip"
	"sync"

	"github.com/danielbodart/tally/internal/player/wire"
)

// DefaultAddr is the address of tally on the cable.
const DefaultAddr = "192.168.2.2:5578"

// queued is how many frames wait for Receive. A frame after that gets lost.
const queued = 256

// ErrNoPlayer tells that no player spoke yet.
var ErrNoPlayer = errors.New("udp: no player yet")

// Carrier is a link.Carrier over UDP.
type Carrier struct {
	conn   *net.UDPConn
	frames chan []byte

	mu   sync.Mutex
	peer netip.AddrPort
}

// Listen opens the UDP address of tally.
func Listen(addr string) (*Carrier, error) {
	a, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenUDP("udp", a)
	if err != nil {
		return nil, err
	}
	c := &Carrier{conn: conn, frames: make(chan []byte, queued)}
	go c.read()
	return c, nil
}

// Addr gives the address that the carrier listens on.
func (c *Carrier) Addr() netip.AddrPort { return c.conn.LocalAddr().(*net.UDPAddr).AddrPort() }

// Send sends a frame to the player.
func (c *Carrier) Send(frame []byte) error {
	c.mu.Lock()
	peer := c.peer
	c.mu.Unlock()
	if !peer.IsValid() {
		return ErrNoPlayer
	}
	_, err := c.conn.WriteToUDPAddrPort(frame, peer)
	return err
}

// Receive gives the frames of the player.
func (c *Carrier) Receive() <-chan []byte { return c.frames }

// Close closes the address. Receive then ends.
func (c *Carrier) Close() error { return c.conn.Close() }

func (c *Carrier) read() {
	defer close(c.frames)
	var buf [2 + wire.MaxData + 1]byte // one more, so that a longer frame shows
	for {
		n, from, err := c.conn.ReadFromUDPAddrPort(buf[:])
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			continue // the cable is out, or the frame is too long
		}
		_, m, err := wire.Decode(buf[:n])
		if err != nil {
			continue
		}
		c.mu.Lock()
		if _, ok := m.(wire.Hello); ok {
			c.peer = from
		}
		ours := c.peer == from
		c.mu.Unlock()
		if !ours {
			continue
		}
		select {
		case c.frames <- append([]byte(nil), buf[:n]...):
		default:
		}
	}
}
