package arctis

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/danielbodart/tally/internal/clock"
	"github.com/danielbodart/tally/internal/provider"
	"github.com/danielbodart/tally/internal/retry"
)

// The times of a session.
const (
	// pollEvery is the time between the safety queries.
	pollEvery = 30 * time.Second
	// settleWait is the longest time that Changes waits for the first
	// replies after an open, before it sends the state.
	settleWait = time.Second
)

// Headset is the Headset of the Arctis Nova 3X dongle. The zero Headset
// is ready to use.
//
// When the headset is not connected, the state has Connected false,
// Battery -1, Charge and Mic unknown, and Bluetooth false. The package
// forgets all values then, and queries them again when the headset
// comes back. Bluetooth is true only while the headset is connected
// and plays its Bluetooth link.
type Headset struct {
	// Log writes one line to the log.
	Log func(string)
	// Clock times the polls and the waits between opens. Nil is the
	// system clock.
	Clock clock.Clock

	// sys is the tree of the hidraw nodes; nil is /sys/class/hidraw.
	// dev is the directory of the device nodes; "" is /dev. open opens a
	// node; nil is the real open. seen gets each message after the
	// session applied it. Tests change them.
	sys  fs.FS
	dev  string
	open func(path string, write bool) (io.ReadWriteCloser, error)
	seen func(msg []byte)

	mu         sync.Mutex
	permLogged bool   // the permission line is in the log
	lastErr    string // the last other open error in the log
}

var _ provider.Headset = (*Headset)(nil)

// Changes finds and opens the dongle, and sends the state at each
// change, and first the state at the start. When the dongle goes, it
// sends a state with Present false and looks for the dongle again,
// after 1 s, doubling to 30 s. A value that the reader did not take yet
// is replaced by the newest. The channel closes when ctx ends.
//
// With opts.ChatMix, it sends 49 01 at each open and each connect of
// the headset, and the state has the position of the ChatMix wheel.
func (h *Headset) Changes(ctx context.Context, opts provider.HeadsetOptions) <-chan provider.HeadsetState {
	out := make(chan provider.HeadsetState, 1)
	log := h.Log
	if log == nil {
		log = func(string) {}
	}
	clk := h.Clock
	if clk == nil {
		clk = clock.Real()
	}
	// Only this goroutine sends, so after the drain there is room. The
	// first value always goes.
	var last provider.HeadsetState
	sent := false
	tell := func(s provider.HeadsetState) {
		if sent && s == last {
			return
		}
		select {
		case <-out:
		default:
		}
		out <- s
		last, sent = s, true
	}
	go func() {
		defer close(out)
		retry.Loop(ctx, clk, func() bool {
			h.run(ctx, clk, log, opts, tell)
			if ctx.Err() != nil {
				return false
			}
			tell(absent)
			return true
		})
	}()
	return out
}

// run finds and opens the dongle, and follows it until it goes or ctx
// ends.
func (h *Headset) run(ctx context.Context, clk clock.Clock, log func(string), opts provider.HeadsetOptions, tell func(provider.HeadsetState)) {
	sys, dev, open := h.sys, h.dev, h.open
	if sys == nil {
		sys = os.DirFS("/sys/class/hidraw")
	}
	if dev == "" {
		dev = "/dev"
	}
	if open == nil {
		open = openNode
	}
	cmdPath, evPath, ok := find(sys, dev)
	if !ok {
		// No dongle is normal: the log stays quiet.
		return
	}
	cmd, err := open(cmdPath, true)
	if err != nil {
		h.openFailed(log, cmdPath, err)
		return
	}
	ev, err := open(evPath, false)
	if err != nil {
		cmd.Close()
		h.openFailed(log, evPath, err)
		return
	}
	h.mu.Lock()
	h.lastErr = ""
	h.mu.Unlock()
	log("arctis: the headset dongle is open")
	err = h.session(ctx, clk, cmd, ev, opts, tell)
	if ctx.Err() == nil {
		log("arctis: the headset dongle went: " + err.Error())
	}
}

// openFailed logs an open error. It logs a permission error one time
// only, and another error only when it is not the last one.
func (h *Headset) openFailed(log func(string), path string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if errors.Is(err, os.ErrPermission) {
		if !h.permLogged {
			h.permLogged = true
			log("arctis: cannot open " + path + ": permission denied; the headset features are off. Add the udev rule of the README.")
		}
		return
	}
	if msg := err.Error(); msg != h.lastErr {
		h.lastErr = msg
		log("arctis: cannot open the headset dongle: " + msg)
	}
}

// session follows an open dongle until a read or a write fails (it
// gives the error) or ctx ends (it gives nil). It closes both nodes.
func (h *Headset) session(ctx context.Context, clk clock.Clock, cmd, ev io.ReadWriteCloser, opts provider.HeadsetOptions, tell func(provider.HeadsetState)) error {
	msgs := make(chan []byte)
	errs := make(chan error, 2)
	done := make(chan struct{})
	var wg sync.WaitGroup
	read := func(n io.Reader) {
		defer wg.Done()
		for {
			buf := make([]byte, reportSize)
			k, err := n.Read(buf)
			if err != nil {
				errs <- err
				return
			}
			if k == 0 {
				continue
			}
			// The rest of buf stays zero: the reports are padded.
			select {
			case msgs <- buf:
			case <-done:
				return
			}
		}
	}
	wg.Add(2)
	go read(cmd)
	go read(ev)

	ping := func(c chan struct{}) func() {
		return func() {
			select {
			case c <- struct{}{}:
			default:
			}
		}
	}
	poll := make(chan struct{}, 1)
	settle := make(chan struct{}, 1)
	ticker := clock.Every(clk, pollEvery, ping(poll))
	timer := clk.AfterFunc(settleWait, ping(settle))
	defer func() {
		ticker.Stop()
		timer.Stop()
		close(done)
		cmd.Close()
		ev.Close()
		wg.Wait()
	}()

	// chatMix turns the software ChatMix on: at the open and at each
	// connect of the headset, as the dongle does not keep it.
	chatMix := func() error {
		if !opts.ChatMix {
			return nil
		}
		_, err := cmd.Write(query(cmdChatMix, 1))
		return err
	}
	ask := func() error {
		for _, c := range queries {
			if _, err := cmd.Write(query(c)); err != nil {
				return err
			}
		}
		return nil
	}
	t := newTracker()
	// The state goes out when the status and the mic are known, or
	// after settleWait: not a short "headset off" at each open.
	waiting := map[byte]bool{cmdStatus: true, cmdMic: true}
	settled := false
	if err := chatMix(); err != nil {
		return err
	}
	if err := ask(); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-errs:
			return err
		case <-poll:
			if err := ask(); err != nil {
				return err
			}
		case <-settle:
			settled = true
			tell(t.state())
		case m := <-msgs:
			again := t.apply(m)
			delete(waiting, m[0])
			if len(waiting) == 0 {
				settled = true
			}
			if settled {
				tell(t.state())
			}
			if h.seen != nil {
				h.seen(m)
			}
			if again {
				if err := chatMix(); err != nil {
					return err
				}
				if err := ask(); err != nil {
					return err
				}
			}
		}
	}
}
