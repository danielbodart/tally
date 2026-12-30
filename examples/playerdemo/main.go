// Command playerdemo shows the pages of the AV deck on the remote, from
// Go, over the USB cable. It switches no device: a tap on a source makes
// it live after 3 s, on the screen only. The PC source has a trackpad and
// a keyboard.
//
//	go run ./examples/playerdemo          # writes each event
//	go run ./examples/playerdemo -mouse   # also moves the pointer and types on this computer
//
// The cable gives this computer the address 192.168.2.2. With -mouse, your
// user needs write access to /dev/uinput. The remote has no password, so
// do not use -mouse with an address that other computers can reach.
package main

import (
	"context"
	"flag"
	"log"
	"os/signal"
	"syscall"

	"github.com/danielbodart/tally/clock"
	"github.com/danielbodart/tally/internal/modules/hid"
	"github.com/danielbodart/tally/internal/player"
	"github.com/danielbodart/tally/internal/player/udp"
	"github.com/danielbodart/tally/look/render"
	"github.com/danielbodart/tally/look/render/raster"
	"github.com/danielbodart/tally/look/render/textwidth"
	"github.com/danielbodart/tally/look/theme"
)

func main() {
	addr := flag.String("listen", udp.DefaultAddr, "the UDP address of tally")
	remote := flag.String("remote", udp.PlayerAddr, "the UDP address of the remote")
	useMouse := flag.Bool("mouse", false, "move the pointer and type on this computer")
	flag.Parse()
	if err := run(*addr, *remote, *useMouse); err != nil {
		log.Fatal(err)
	}
}

func run(addr, remote string, useMouse bool) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	m, err := textwidth.New()
	if err != nil {
		return err
	}
	ras, err := raster.New()
	if err != nil {
		return err
	}
	target := hid.LogOnly()
	if useMouse {
		target = hid.Uinput()
	}
	pc, err := target.Open(func(s string) { log.Print(s) })
	if err != nil {
		return err
	}
	defer pc.Close()
	carrier, err := udp.Listen(addr, remote)
	if err != nil {
		return err
	}
	log.Printf("wait for the remote on %s", carrier.Addr())

	inputs := make(chan player.Input, 64)
	p := player.New(render.Renderer{M: m, Layout: look()}, ras, carrier, clock.Real(), func(i player.Input) {
		select {
		case inputs <- i:
		case <-ctx.Done():
		}
	}, func(s string) { log.Print(s) })
	ended := make(chan struct{})
	go func() { defer close(ended); p.Run(ctx) }()
	d := newDemo(pc, clock.Real(), p.Show, log.Printf)
	d.show()
	for {
		select {
		case i := <-inputs:
			d.input(i)
		case f := <-d.due:
			f()
		case <-ended:
			return nil
		}
	}
}

// look is the look of examples/avdeck/layout.json.
func look() theme.Layout {
	l := theme.Defaults()
	l.Key.LiveStyle = theme.LiveOutline
	l.Key.LiveDot = true
	l.Colors.Active, l.Colors.Pending = "#FFFFFF", "#F0962E"
	return l
}
