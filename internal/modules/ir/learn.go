package ir

import (
	"context"
	"errors"

	wire "github.com/danielbodart/tally/driver/ir"
)

// DefaultDevice is the receiver of `tally ir learn` with no --device.
const DefaultDevice = "/dev/lirc0"

// Usage is the usage line of `tally ir`.
func (*mod) Usage() string {
	return "  tally ir learn [--device PATH]            print the code of each press of a remote\n" +
		"                                            until Ctrl+C (PATH: " + DefaultDevice + ")"
}

// Command runs `tally ir learn [--device PATH]`: it listens on the
// receiver of a LIRC device and prints the code of each press, one line
// for each run of frames, such as "rc6-6-28 0x0081A0C x3". A frame that
// no protocol fits prints as "raw +2664 -888 ...". Put a line in the
// "codes" of a device in the "ir" section. It runs until ctx ends.
func (m *mod) Command(ctx context.Context, args []string, print, log func(string)) error {
	if len(args) == 0 || args[0] != "learn" {
		return errors.New("ir: the command is `tally ir learn [--device PATH]`")
	}
	path := DefaultDevice
	switch rest := args[1:]; {
	case len(rest) == 0:
	case len(rest) == 2 && rest[0] == "--device" && rest[1] != "":
		path = rest[1]
	default:
		return errors.New("ir learn: the only option is --device PATH")
	}
	if m.o.Open == nil {
		return errors.New("ir learn: this system has no LIRC devices")
	}
	dev, err := m.o.Open(path)
	if err != nil {
		return errors.New("ir learn: " + err.Error())
	}
	if !dev.Can().Receive {
		_ = dev.Close()
		return errors.New("ir learn: " + path + " cannot receive")
	}
	log("listening on " + path + ": press each key of the remote; Ctrl+C ends")
	l := learner{print: print}
	done := make(chan error, 1)
	go func() { done <- dev.Receive(l.feed) }()
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = dev.Close()
		<-done
		err = nil
	}
	l.end()
	if err != nil {
		_ = dev.Close()
		return errors.New("ir learn: " + err.Error())
	}
	return nil
}

// learner collects the pulses of one press, and prints its codes at the
// timeout that ends the press. Only Receive calls feed.
type learner struct {
	print func(string)
	d     []int
}

func (l *learner) feed(d int, timeout bool) {
	l.d = append(l.d, d)
	if timeout {
		l.end()
	}
}

// end prints the codes of the press so far.
func (l *learner) end() {
	for _, r := range wire.Runs(wire.Split(l.d)) {
		l.print(r.String())
	}
	l.d = l.d[:0]
}
