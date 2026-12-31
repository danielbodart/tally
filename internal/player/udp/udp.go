// Package udp carries the frames of a player over the network of its USB
// cable. The address of tally is fixed, and tally answers to the address of
// the newest frame. There is only one player.
//
// A firewall drops what the player sends, until tally sends something to
// the player. So tally calls the player each second.
//
// Who is on the cable can get the key of the player. So a frame counts only
// if it came in on the network adapter that has the address of tally, and
// from the address of the player. Package secure does the rest.
package udp

import (
	"errors"
	"net"
	"net/netip"
	"sync"
	"time"

	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/secure"
)

// callEvery is the time between two calls.
const callEvery = time.Second

// queued is how many frames wait for Receive. A frame after that gets lost.
const queued = 256

// ErrNoPlayer tells that no player spoke yet.
var ErrNoPlayer = errors.New("udp: no player yet")

// Carrier is a secure.Below over UDP.
type Carrier struct {
	conn   *net.UDPConn
	hail   byte       // what a call says: 1 if tally also has a radio
	player netip.Addr // takes frames only from here; any address if not valid
	frames chan secure.Frame
	closed chan struct{}

	mu   sync.Mutex
	peer netip.AddrPort
}

// Listen opens the UDP address of tally. It calls the address of the
// player and takes no other sender, if that is not "". With radio, the call
// tells the player that it can use its radio.
func Listen(addr, player string, radio bool) (*Carrier, error) {
	a, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		return nil, err
	}
	var to *net.UDPAddr
	if player != "" {
		if to, err = net.ResolveUDPAddr("udp", player); err != nil {
			return nil, err
		}
	}
	conn, err := net.ListenUDP("udp", a)
	if err != nil {
		return nil, err
	}
	c := &Carrier{conn: conn, frames: make(chan secure.Frame, queued), closed: make(chan struct{})}
	if radio {
		c.hail = 1
	}
	if err := arrivals(conn); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if to != nil {
		c.player = to.AddrPort().Addr().Unmap()
	}
	if to != nil {
		go c.call(to)
	}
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
func (c *Carrier) Receive() <-chan secure.Frame { return c.frames }

// Close closes the address. Receive then ends.
func (c *Carrier) Close() error { return c.conn.Close() }

// call sends a byte that is no frame.
func (c *Carrier) call(player *net.UDPAddr) {
	t := time.NewTicker(callEvery)
	defer t.Stop()
	for {
		_, _ = c.conn.WriteToUDP([]byte{c.hail}, player) // the cable can be out
		select {
		case <-t.C:
		case <-c.closed:
			return
		}
	}
}

func (c *Carrier) read() {
	defer close(c.frames)
	defer close(c.closed)
	var buf [link.MaxFrame + 1]byte // one more, so that a longer frame shows
	var control [64]byte
	on := adapter{address: c.Addr().Addr()}
	for {
		n, size, _, from, err := c.conn.ReadMsgUDPAddrPort(buf[:], control[:])
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			continue // the cable is out, or the frame is too long
		}
		if n == 0 || n > link.MaxFrame || c.player.IsValid() && c.player != from.Addr().Unmap() || !on.right(control[:size]) {
			continue
		}
		c.mu.Lock()
		c.peer = from
		c.mu.Unlock()
		select {
		case c.frames <- secure.Frame{Bytes: append([]byte(nil), buf[:n]...), Cable: from.String(), Reply: func(b []byte) error {
			_, err := c.conn.WriteToUDPAddrPort(b, from)
			return err
		}}:
		default:
		}
	}
}
