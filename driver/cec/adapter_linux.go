package cec

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"syscall"
	"unsafe"
)

// The structs and ioctls of linux/cec.h (Linux 6.x uapi). The layout is
// the same on amd64 and arm64: abi_linux_test.go checks the sizes and
// the offsets against the header.

const maxLogAddrs = 4

// cecMsg is struct cec_msg: 56 bytes.
type cecMsg struct {
	txTs, rxTs                    uint64
	len, timeout, sequence, flags uint32
	msg                           [MaxFrame]byte
	reply, rxStatus, txStatus     uint8
	txArbLostCnt, txNackCnt       uint8
	txLowDriveCnt, txErrorCnt     uint8
}

// cecCaps is struct cec_caps: 76 bytes.
type cecCaps struct {
	driver, name                             [32]byte
	availableLogAddrs, capabilities, version uint32
}

// cecLogAddrs is struct cec_log_addrs: 92 bytes.
type cecLogAddrs struct {
	logAddr                                        [maxLogAddrs]uint8
	logAddrMask                                    uint16
	cecVersion, numLogAddrs                        uint8
	vendorID, flags                                uint32
	osdName                                        [15]byte
	primaryDeviceType, logAddrType, allDeviceTypes [maxLogAddrs]uint8
	features                                       [maxLogAddrs][12]uint8
}

// cecEvent is struct cec_event: 80 bytes. raw is the union.
type cecEvent struct {
	ts           uint64
	event, flags uint32
	raw          [16]uint32
}

// cecStateChange is struct cec_event_state_change, at the start of the
// union.
type cecStateChange struct {
	physAddr, logAddrMask, haveConnInfo uint16
}

// The ioctl numbers: _IOR, _IOW and _IOWR of type 'a' with the sizes
// above.
const (
	ioctlGCaps     = 0xc04c6100 // CEC_ADAP_G_CAPS
	ioctlGPhysAddr = 0x80026101 // CEC_ADAP_G_PHYS_ADDR
	ioctlGLogAddrs = 0x805c6103 // CEC_ADAP_G_LOG_ADDRS
	ioctlSLogAddrs = 0xc05c6104 // CEC_ADAP_S_LOG_ADDRS
	ioctlTransmit  = 0xc0386105 // CEC_TRANSMIT
	ioctlReceive   = 0xc0386106 // CEC_RECEIVE
	ioctlDQEvent   = 0xc0506107 // CEC_DQEVENT
	ioctlGMode     = 0x80046108 // CEC_G_MODE
	ioctlSMode     = 0x40046109 // CEC_S_MODE
)

// Values of the header.
const (
	modeInitiator = 0x01 // CEC_MODE_INITIATOR
	modeFollower  = 0x10 // CEC_MODE_FOLLOWER

	txStatusOK         = 1 << 0
	txStatusArbLost    = 1 << 1
	txStatusNack       = 1 << 2
	txStatusLowDrive   = 1 << 3
	txStatusError      = 1 << 4
	txStatusMaxRetries = 1 << 5
	txStatusAborted    = 1 << 6
	txStatusTimeout    = 1 << 7
	rxStatusOK         = 1 << 0

	eventStateChange  = 1 // CEC_EVENT_STATE_CHANGE
	eventLostMsgs     = 2 // CEC_EVENT_LOST_MSGS
	eventFlInitial    = 1 << 0
	logAddrInvalid    = 0xff
	logAddrTypeRecord = 1    // CEC_LOG_ADDR_TYPE_RECORD
	primTypeRecord    = 1    // CEC_OP_PRIM_DEVTYPE_RECORD
	allTypeRecord     = 0x40 // CEC_OP_ALL_DEVTYPE_RECORD
	cecVersion14      = 5    // CEC_OP_CEC_VERSION_1_4
	vendorIDNone      = 0xffffffff
)

// The bits of struct pollfd.
const (
	pollIn  = 0x1
	pollPri = 0x2
	pollErr = 0x8
	pollHup = 0x10
)

type pollFd struct {
	fd             int32
	events, revent int16
}

func ioctl(fd int, req uintptr, arg unsafe.Pointer) error {
	for {
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), req, uintptr(arg))
		switch e {
		case 0:
			return nil
		case syscall.EINTR:
			continue
		}
		return e
	}
}

// Adapter is one open CEC adapter. Its methods are safe from any
// goroutine. Open it with Open; Close it at the end.
type Adapter struct {
	path        string
	fd          int
	wake, waker int // the pipe that ends the reader
	msgs        chan Message
	events      chan Event
	done        chan struct{}

	mu      sync.Mutex
	closed  bool
	pending map[uint32]chan uint8
	claim   *claim
}

// claim is the logical address that Claim got.
type claim struct {
	la   LogAddr
	mask uint16
	name string
}

// queue is the room in the channels of Messages and Events. When the
// reader of a channel is too slow, newer values are dropped.
const queue = 64

// Open opens the adapter at path, such as /dev/cec0. It changes nothing
// on the bus: Info reads, and Claim and Follow join the bus.
func Open(path string) (*Adapter, error) {
	fd, err := syscall.Open(path, syscall.O_RDWR|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("cec: cannot open " + path + ": " + err.Error())
	}
	var caps cecCaps
	if err := ioctl(fd, ioctlGCaps, unsafe.Pointer(&caps)); err != nil {
		_ = syscall.Close(fd)
		return nil, errors.New("cec: " + path + " is not a CEC adapter: " + err.Error())
	}
	var p [2]int
	if err := syscall.Pipe2(p[:], syscall.O_CLOEXEC|syscall.O_NONBLOCK); err != nil {
		_ = syscall.Close(fd)
		return nil, errors.New("cec: " + err.Error())
	}
	a := &Adapter{path: path, fd: fd, wake: p[0], waker: p[1], msgs: make(chan Message, queue),
		events: make(chan Event, queue), done: make(chan struct{}), pending: map[uint32]chan uint8{}}
	go a.read()
	return a, nil
}

// Path is the path of the adapter.
func (a *Adapter) Path() string { return a.path }

// Info reads the capabilities and the addresses of the adapter.
func (a *Adapter) Info() (Info, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return Info{}, ErrClosed
	}
	var caps cecCaps
	var pa uint16
	var las cecLogAddrs
	for _, c := range []struct {
		req uintptr
		arg unsafe.Pointer
	}{{ioctlGCaps, unsafe.Pointer(&caps)}, {ioctlGPhysAddr, unsafe.Pointer(&pa)}, {ioctlGLogAddrs, unsafe.Pointer(&las)}} {
		if err := ioctl(a.fd, c.req, c.arg); err != nil {
			return Info{}, a.fail("info", err)
		}
	}
	return Info{Driver: cstr(caps.driver[:]), Name: cstr(caps.name[:]), Available: int(caps.availableLogAddrs),
		PhysAddr: PhysAddr(pa), LogAddrs: claimed(&las), OSDName: cstr(las.osdName[:])}, nil
}

// claimed gives the logical addresses of las.
func claimed(las *cecLogAddrs) []LogAddr {
	var out []LogAddr
	for i := 0; i < int(las.numLogAddrs) && i < maxLogAddrs; i++ {
		if las.logAddr[i] != logAddrInvalid {
			out = append(out, LogAddr(las.logAddr[i]))
		}
	}
	return out
}

func cstr(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return string(b)
}

// Claim claims one recording device address (1, 2 or 9) with the name
// osdName (at most 14 bytes), as CEC 1.4. The kernel then tells the bus
// with Report Physical Address, and answers Give Physical Address and
// Give OSD Name by itself. Claim blocks until the claim ends.
//
// When the adapter already has addresses with the same name and a
// recording type, Claim takes them: tally ran before and did not
// release them. Addresses of another program give an InUseError, and
// Claim changes nothing.
//
// Claim holds the lock of the adapter while the kernel claims, so the
// other calls wait for it. A claim takes about one second at most.
func (a *Adapter) Claim(osdName string) (LogAddr, error) {
	if len(osdName) > 14 {
		return 0, errors.New("cec: the name " + strconv.Quote(osdName) + " has more than 14 bytes")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return 0, ErrClosed
	}
	if a.claim != nil {
		return a.claim.la, nil
	}
	var now cecLogAddrs
	if err := ioctl(a.fd, ioctlGLogAddrs, unsafe.Pointer(&now)); err != nil {
		return 0, a.fail("claim", err)
	}
	if las := claimed(&now); len(las) > 0 || now.logAddrMask != 0 {
		if cstr(now.osdName[:]) == osdName && now.logAddrType[0] == logAddrTypeRecord && len(las) > 0 {
			a.claim = &claim{la: las[0], mask: now.logAddrMask, name: osdName}
			return las[0], nil
		}
		return 0, &InUseError{OSDName: cstr(now.osdName[:]), LogAddrs: las}
	}
	las := cecLogAddrs{cecVersion: cecVersion14, numLogAddrs: 1, vendorID: vendorIDNone}
	copy(las.osdName[:], osdName)
	las.primaryDeviceType[0] = primTypeRecord
	las.logAddrType[0] = logAddrTypeRecord
	las.allDeviceTypes[0] = allTypeRecord
	if err := a.blocking(&las); err != nil {
		if errors.Is(err, syscall.EBUSY) {
			return 0, ErrInUse
		}
		return 0, a.fail("claim", err)
	}
	if las.logAddr[0] == logAddrInvalid {
		return 0, ErrNoAddress
	}
	a.claim = &claim{la: LogAddr(las.logAddr[0]), mask: las.logAddrMask, name: osdName}
	return a.claim.la, nil
}

// Release gives back the address of Claim, if the adapter still has it.
// The kernel then has no logical address. It does nothing when the
// addresses are another program's now.
func (a *Adapter) Release() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.release()
}

func (a *Adapter) release() error {
	c := a.claim
	a.claim = nil
	if c == nil || a.closed {
		return nil
	}
	var now cecLogAddrs
	if err := ioctl(a.fd, ioctlGLogAddrs, unsafe.Pointer(&now)); err != nil {
		return a.fail("release", err)
	}
	if !c.holds(&now) {
		return nil
	}
	var none cecLogAddrs
	if err := a.blocking(&none); err != nil {
		return a.fail("release", err)
	}
	return nil
}

// blocking runs a claim or a release on a second, blocking file of the
// adapter, so that the kernel waits until it ends. The logical
// addresses are the adapter's, not a file's. The main file stays
// non-blocking: its reader must never block.
func (a *Adapter) blocking(las *cecLogAddrs) error {
	fd, err := syscall.Open(a.path, syscall.O_RDWR|syscall.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	return ioctl(fd, ioctlSLogAddrs, unsafe.Pointer(las))
}

// Follow makes this adapter a follower: Messages then gets the messages
// to its address and the broadcasts. It is the shared follower mode:
// see the package doc. A follower must answer the messages to it; see
// Answer.
func (a *Adapter) Follow() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return ErrClosed
	}
	mode := uint32(modeInitiator | modeFollower)
	if err := ioctl(a.fd, ioctlSMode, unsafe.Pointer(&mode)); err != nil {
		return a.fail("follow", err)
	}
	return nil
}

// Self gives the claimed logical address.
func (a *Adapter) Self() (LogAddr, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.claim == nil {
		return 0, false
	}
	return a.claim.la, true
}

// Transmit sends m from the claimed address (it sets m.From) and waits
// until the bus took it. ErrNoAck tells that no device at m.To took it.
// It does not wait for a reply: the reply comes on Messages.
func (a *Adapter) Transmit(ctx context.Context, m Message) error {
	if len(m.Data) > MaxFrame-1 {
		return errors.New("cec: a message has at most 15 bytes after the header")
	}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return ErrClosed
	}
	if a.claim == nil {
		a.mu.Unlock()
		return ErrNotClaimed
	}
	m.From = a.claim.la
	f := m.Frame()
	c := cecMsg{len: uint32(len(f))}
	copy(c.msg[:], f)
	if err := ioctl(a.fd, ioctlTransmit, unsafe.Pointer(&c)); err != nil {
		err = a.transmitFailed(m, err)
		a.mu.Unlock()
		return err
	}
	ch := make(chan uint8, 1)
	a.pending[c.sequence] = ch
	a.mu.Unlock()
	select {
	case st := <-ch:
		return txError(m, st)
	case <-ctx.Done():
		a.mu.Lock()
		delete(a.pending, c.sequence)
		a.mu.Unlock()
		return ctx.Err()
	case <-a.done:
		return ErrClosed
	}
}

// transmitFailed gives the error of a failed CEC_TRANSMIT. a.mu is
// held. ENONET tells that the adapter claims its addresses again (after
// a hotplug, or another program's claim). EINVAL and EPERM can tell that
// another program cleared or changed the addresses: then the claim is
// gone. Else EINVAL is a bad message, such as a bad cec.raw frame, and
// the claim stays.
func (a *Adapter) transmitFailed(m Message, err error) error {
	switch {
	case errors.Is(err, syscall.ENONET):
		a.claim = nil
		return ErrNotClaimed
	case errors.Is(err, syscall.EINVAL), errors.Is(err, syscall.EPERM):
		var now cecLogAddrs
		if e := ioctl(a.fd, ioctlGLogAddrs, unsafe.Pointer(&now)); e == nil && !a.claim.holds(&now) {
			a.claim = nil
			return ErrNotClaimed
		}
	}
	return a.fail("transmit "+m.String(), err)
}

// holds tells if the adapter's addresses now are still the ones of the
// claim: the same mask and the same name.
func (c *claim) holds(now *cecLogAddrs) bool {
	return now.logAddrMask != 0 && now.logAddrMask == c.mask && cstr(now.osdName[:]) == c.name
}

// statusLost is the status that failPending gives: no real result has
// a tx status of 0.
const statusLost = 0

// failPending fails every transmit that waits: the kernel dropped
// received messages (CEC_EVENT_LOST_MSGS), so their results can be
// lost too, and a Transmit would wait for ever.
func (a *Adapter) failPending() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for seq, ch := range a.pending {
		ch <- statusLost
		delete(a.pending, seq)
	}
}

// txError gives the error of a transmit status, or nil.
func txError(m Message, st uint8) error {
	switch {
	case st == statusLost:
		return fmt.Errorf("cec: transmit %s: %w", m, ErrStatusLost)
	case st&txStatusOK != 0:
		return nil
	case st&txStatusNack != 0:
		return ErrNoAck
	}
	why := "failed"
	switch {
	case st&txStatusArbLost != 0:
		why = "arbitration lost"
	case st&txStatusLowDrive != 0:
		why = "low drive on the bus"
	case st&txStatusTimeout != 0:
		why = "timeout"
	case st&txStatusAborted != 0:
		why = "aborted"
	case st&txStatusError != 0, st&txStatusMaxRetries != 0:
		why = "error"
	}
	return errors.New("cec: transmit " + m.String() + ": " + why)
}

func (a *Adapter) fail(what string, err error) error {
	return errors.New("cec: " + a.path + ": " + what + ": " + err.Error())
}

// Messages gives the received messages: only after Follow, and not the
// messages that the kernel answers by itself. It closes at Close, or
// when the adapter goes away.
func (a *Adapter) Messages() <-chan Message { return a.msgs }

// Events gives the changes of the adapter. It closes at Close, or when
// the adapter goes away.
func (a *Adapter) Events() <-chan Event { return a.events }

// Done closes when the reader ends: at Close, or when the adapter goes
// away.
func (a *Adapter) Done() <-chan struct{} { return a.done }

// Close releases the address of Claim (see Release), and closes the
// adapter.
func (a *Adapter) Close() error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	err := a.release()
	a.closed = true
	a.mu.Unlock()
	_, _ = syscall.Write(a.waker, []byte{0})
	<-a.done
	_ = syscall.Close(a.wake)
	_ = syscall.Close(a.waker)
	if e := syscall.Close(a.fd); err == nil && e != nil {
		err = e
	}
	return err
}

// read is the reader: it waits for messages and events on the adapter,
// gives the results of transmits to Transmit, and the rest to the
// channels.
func (a *Adapter) read() {
	defer func() {
		close(a.msgs)
		close(a.events)
		close(a.done)
	}()
	fds := []pollFd{{fd: int32(a.fd), events: pollIn | pollPri}, {fd: int32(a.wake), events: pollIn}}
	for {
		fds[0].revent, fds[1].revent = 0, 0
		_, _, e := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&fds[0])), uintptr(len(fds)), 0, 0, 0, 0)
		if e == syscall.EINTR {
			continue
		}
		if e != 0 || fds[1].revent != 0 {
			return
		}
		r := fds[0].revent
		if r&pollPri != 0 {
			a.dequeueEvents()
		}
		if r&pollIn != 0 {
			a.receive()
		}
		if r&(pollErr|pollHup) != 0 {
			return
		}
	}
}

func (a *Adapter) dequeueEvents() {
	for {
		var ev cecEvent
		if ioctl(a.fd, ioctlDQEvent, unsafe.Pointer(&ev)) != nil {
			return
		}
		out := Event{Initial: ev.flags&eventFlInitial != 0}
		switch ev.event {
		case eventStateChange:
			sc := (*cecStateChange)(unsafe.Pointer(&ev.raw[0]))
			out.Kind, out.PhysAddr, out.LogAddrMask = EventState, PhysAddr(sc.physAddr), sc.logAddrMask
		case eventLostMsgs:
			out.Kind, out.Lost = EventLost, ev.raw[0]
			a.failPending()
		default:
			continue
		}
		select {
		case a.events <- out:
		default:
		}
	}
}

func (a *Adapter) receive() {
	for {
		var c cecMsg
		if ioctl(a.fd, ioctlReceive, unsafe.Pointer(&c)) != nil {
			return
		}
		if c.sequence != 0 && c.txStatus != 0 && c.rxStatus == 0 {
			a.mu.Lock()
			ch := a.pending[c.sequence]
			delete(a.pending, c.sequence)
			a.mu.Unlock()
			if ch != nil {
				ch <- c.txStatus
			}
			continue
		}
		if c.rxStatus&rxStatusOK == 0 || c.len == 0 || c.len > MaxFrame {
			continue
		}
		m, err := ParseFrame(c.msg[:c.len])
		if err != nil {
			continue
		}
		select {
		case a.msgs <- m:
		default:
		}
	}
}
