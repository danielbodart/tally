// Package update gives a remote the program that belongs to this tally,
// over the link that they have. docs/harmony-remote.md, "Updates over the
// link", has the rules and the reasons. remote/src/update.zig is the other
// side. The messages are those of package frozen.
package update

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/wire/frozen"
)

// maxProgram is the most bytes of a program that a remote takes. It never
// gets smaller: see remote/src/update.zig.
const (
	maxProgram = 1 << 20
	maxFile    = 1 << 15 * frozen.ChunkSize
)

// ErrSize is a program that is too large for a remote.
var ErrSize = errors.New("the program for the remote is empty or too large")

// Program is a program, ready to go.
type Program struct {
	offer frozen.Offer
	file  []byte
}

// Pack makes the file of a program.
func Pack(program []byte) (*Program, error) {
	sum := sha256.Sum256(program)
	b := bytes.NewBuffer(sum[:])
	w, err := flate.NewWriter(b, flate.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err = w.Write(program); err == nil {
		err = w.Close()
	}
	if err != nil {
		return nil, err
	}
	if len(program) == 0 || len(program) > maxProgram || b.Len() > maxFile {
		return nil, ErrSize
	}
	return &Program{frozen.Offer{Size: uint32(len(program)), File: uint32(b.Len()), Program: frozen.Sum(sum[:6])}, b.Bytes()}, nil
}

// String names the program, as the remote and its starter do.
func (p *Program) String() string { return name(p.offer.Program) }

func name(s frozen.Sum) string { return hex.EncodeToString(s[:4]) }

// Carrier answers the messages for the update, and gives all others to the
// session on top of it.
type Carrier struct {
	link.Carrier
	program *Program // nil: this tally has none
	log     func(string)
	told    string
	frames  <-chan []byte
	stop    func()
}

// Over makes the carrier. under must be a sealed one: only then does the
// remote know that the program is from its own tally.
func Over(under *secure.Carrier, program *Program, log func(string)) *Carrier {
	c := &Carrier{Carrier: under, program: program, log: log}
	c.frames, c.stop = secure.Pipe(under.Receive(), func(b []byte) ([]byte, bool) {
		if frozen.Is(b) {
			c.take(b)
			return nil, false
		}
		return b, b != nil
	})
	return c
}

// Receive gives the frames that are for the session.
func (c *Carrier) Receive() <-chan []byte { return c.frames }

// Close ends the carrier, and the one below.
func (c *Carrier) Close() error {
	c.stop()
	return c.Carrier.Close()
}

func (c *Carrier) take(b []byte) {
	m, err := frozen.Decode(b)
	if err != nil {
		return
	}
	switch m := m.(type) {
	case frozen.Have:
		var o frozen.Offer
		if c.program != nil {
			o = c.program.offer
			c.tell(m)
		}
		_ = c.Send(o.Encode())
	case frozen.Need:
		if c.program == nil {
			return
		}
		file := c.program.file
		for i := int(m.First); i < int(m.First)+min(int(m.Count), frozen.Burst) && i*frozen.ChunkSize < len(file); i++ {
			at := i * frozen.ChunkSize
			_ = c.Send(frozen.Chunk{Index: uint16(i), Bytes: file[at:min(at+frozen.ChunkSize, len(file))]}.Encode())
		}
	}
}

// tell logs what the remote does with the program, when that changes.
func (c *Carrier) tell(h frozen.Have) {
	s := ""
	ours := c.program
	switch {
	case h.Runs == ours.offer.Program:
		s = fmt.Sprintf("the remote runs the program of this tally, %s", ours)
	case h.State == frozen.ByHand:
		s = "the remote takes no update: a person started its program, or its starter is an old one"
	case h.Refused == ours.offer.Program:
		s = fmt.Sprintf("the program %s did not work on the remote, which stays with %s", ours, name(h.Runs))
	case h.State == frozen.Ready:
		s = fmt.Sprintf("the remote runs the program %s: an update to %s starts", name(h.Runs), ours)
	case h.State == frozen.Failed:
		s = fmt.Sprintf("the remote could not store the program %s: look at its storage, and restart it", ours)
	case h.State == frozen.Kept:
		s = fmt.Sprintf("a person installed the program %s on the remote: it stays until tally has another one than %s", name(h.Runs), ours)
	case h.State == frozen.Power:
		s = fmt.Sprintf("the update to %s waits: the battery of the remote is low", ours)
	default:
		s = fmt.Sprintf("the remote has the program %s, and starts it when its display is off", ours)
	}
	if s != c.told {
		c.told = s
		c.log(s)
	}
}
