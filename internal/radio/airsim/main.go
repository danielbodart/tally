//go:build linux

// Command airsim runs the model of the dongle, the air and the radio of a
// remote (driver/harmonyrf/harmonyrftest) for the real programs:
//
//	--remote PATH       a socket in place of /dev/rfspi
//	--dongle PATH       a socket in place of the dongle: "radio" of a surface, or `tally radio --port`
//	--bridge HOST:PORT  or the carrier of internal/radio, joined to a tally that speaks UDP
//	--tally ADDR,ADDR   or the link of tally over this radio and the cable: its own address, and the one of the
//	                    remote. It gives a book with one key, and prints each event of the remote
//	--key FILE          with --tally, the file with the key of the remote
//
// The sockets are Unix sockets that keep the packets apart. It ends at the
// end of stdin, and then prints what went over the air. "KEY ON THE AIR" is
// a frame of the radio that could give a key.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/driver/harmonyrf"
	"github.com/danielbodart/tally/driver/harmonyrf/harmonyrftest"
	"github.com/danielbodart/tally/internal/player/link"
	"github.com/danielbodart/tally/internal/player/secure"
	"github.com/danielbodart/tally/internal/player/udp"
	"github.com/danielbodart/tally/internal/player/wire"
	"github.com/danielbodart/tally/internal/radio"
)

func main() {
	a := harmonyrftest.Usual()
	remote := flag.String("remote", "", "the socket for the remote")
	dongle := flag.String("dongle", "", "the socket for the dongle")
	bridge := flag.String("bridge", "", "the address of a tally over UDP")
	tally := flag.String("tally", "", "the address of tally on the cable, a comma, and the one of the remote")
	key := flag.String("key", "", "the file with the key of the remote")
	unpaired := flag.Bool("unpaired", false, "the two do not know each other")
	hub := flag.Bool("hub", false, "the remote is paired with a Hub")
	flag.Float64Var(&a.Loss, "loss", 0, "the part of the packets that gets lost")
	flag.Float64Var(&a.Repeat, "repeat", 0, "the part of the frames that comes twice")
	flag.IntVar(&a.Retries, "retries", 0, "how often the radio sends a frame again")
	flag.DurationVar(&a.Exchange, "exchange", a.Exchange, "the time for a frame and its answer")
	flag.DurationVar(&a.Relink, "relink", a.Relink, "the most time to find each other")
	flag.Uint64Var(&a.Seed, "seed", 1, "another number gives other losses")
	flag.Parse()

	r := harmonyrftest.New(a, !*unpaired && !*hub)
	if *hub {
		r.PairWithHub([4]byte{1, 2, 3, 4})
	}
	if *remote != "" {
		serve(*remote, r.Remote)
	}
	if *dongle != "" {
		serve(*dongle, r.Dongle)
	}
	if *bridge != "" || *tally != "" {
		store := secure.File(*key)
		air := radio.Listen(func() (harmonyrf.Port, error) { return ear{r.Dongle(), store}, nil }, clock.Real(), func(s string) { log.Print(s) })
		if *bridge != "" {
			join(*bridge, air)
		} else {
			play(*tally, air, store)
		}
	}
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
	fmt.Printf("%+v\n", r.Counts())
}

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// serve gives each program that connects a new end.
func serve(path string, open func() *harmonyrftest.End) {
	l, err := net.Listen("unixpacket", path)
	check(err)
	go func() {
		for {
			c, err := l.Accept()
			check(err)
			e := open()
			go func() {
				defer c.Close()
				for {
					b, err := e.Read()
					if err != nil {
						return
					}
					if _, err := c.Write(b); err != nil {
						return
					}
				}
			}()
			go func() {
				defer e.Close()
				b := make([]byte, 64)
				for {
					n, err := c.Read(b)
					if err != nil || n == 0 || e.Write(b[:n]) != nil {
						return
					}
				}
			}()
		}
	}()
}

func join(to string, c *radio.Carrier) {
	u, err := net.Dial("udp", to)
	check(err)
	go func() {
		for f := range c.Receive() {
			_, _ = u.Write(f.Bytes)
		}
	}()
	go func() {
		b := make([]byte, 64)
		for {
			if n, err := u.Read(b); err == nil {
				_ = c.Send(b[:n])
			}
		}
	}()
}

// ear hears each frame on the air, as somebody nearby does.
type ear struct {
	*harmonyrftest.End
	store secure.File
}

func (e ear) Write(b []byte) error {
	e.listen(b)
	return e.End.Write(b)
}

func (e ear) Read() ([]byte, error) {
	b, err := e.End.Read()
	e.listen(b)
	return b, err
}

func (e ear) listen(b []byte) {
	if len(b) != 30 {
		return // no frame of the remote
	}
	key, _ := e.store.Load()
	if _, pair := secure.Paired(b[3:20]); pair || key != nil && bytes.Contains(b, key[:8]) {
		fmt.Println("KEY ON THE AIR")
	}
}

// play is tally with a book of one page and one hard key.
func play(addresses string, air secure.Below, store secure.File) {
	own, remote, _ := strings.Cut(addresses, ",")
	c := radio.NewBoth(func() (secure.Below, error) { return udp.Listen(own, remote, true) }, air, clock.Real())
	blocks := link.Blocks{}
	add := func(b []byte) wire.ID {
		blocks[wire.IDOf(b)] = b
		return wire.IDOf(b)
	}
	// Play has an infrared signal, so a key that does not reach tally shows.
	keys := add(wire.Keys{{Code: 207, Flags: wire.KeyShort, Protocol: 1, Frames: 3, Signal: 0x8163e}}.Bytes())
	book := add(wire.Book{Keys: keys, Pages: []wire.ID{add(wire.Page{Name: 1}.Bytes())}}.Bytes())
	s := link.New(secure.New(c, store, clock.Real(), func(s string) { fmt.Println("link:", s) }), clock.Real(), byte(os.Getpid()), func(o link.Output) {
		switch o := o.(type) {
		case link.Event:
			fmt.Printf("event %d after %d ms\n", o.Seq, int(o.Age)*10)
		default:
			fmt.Printf("%T\n", o)
		}
	})
	s.Show(book, blocks)
	go s.Run(context.Background())
}
