package cec

import (
	"errors"
	"strconv"
	"strings"
)

// Errors of the adapter.
var (
	// ErrUnsupported is the error of Open on a system with no kernel CEC
	// API.
	ErrUnsupported = errors.New("cec: the kernel CEC API needs Linux")
	// ErrClosed is the error of a call after Close.
	ErrClosed = errors.New("cec: the adapter is closed")
	// ErrNotClaimed is the error of Transmit with no logical address of
	// this adapter: before Claim, or after another program cleared it.
	ErrNotClaimed = errors.New("cec: no logical address is claimed")
	// ErrNoAddress is the error of Claim when all recording addresses
	// (1, 2 and 9) are in use on the bus.
	ErrNoAddress = errors.New("cec: no free recording address on the bus")
	// ErrStatusLost is the error of Transmit when the kernel dropped
	// received messages: the result of the transmit can be lost. The
	// message may have gone on the bus.
	ErrStatusLost = errors.New("the status of the transmit was lost")
	// ErrNoAck tells that no device took a message: the destination is
	// not on the bus.
	ErrNoAck = errors.New("cec: no device took the message")
)

// InUseError is the error of Claim when another program has logical
// addresses on the adapter. errors.Is(err, ErrInUse) is true for it.
type InUseError struct {
	// OSDName is the name of the other program's addresses.
	OSDName  string
	LogAddrs []LogAddr
}

// ErrInUse matches an InUseError.
var ErrInUse = errors.New("cec: the adapter is in use by another program")

func (e *InUseError) Error() string {
	las := make([]string, 0, len(e.LogAddrs))
	for _, la := range e.LogAddrs {
		las = append(las, strconv.Itoa(int(la)))
	}
	return ErrInUse.Error() + " (name " + strconv.Quote(e.OSDName) + ", addresses " + strings.Join(las, ",") + ")"
}

func (e *InUseError) Is(target error) bool { return target == ErrInUse }

// Info is what the adapter tells of itself. It changes nothing.
type Info struct {
	// Driver and Name are the kernel driver and the adapter's name.
	Driver, Name string
	// Available is how many logical addresses the adapter can have.
	Available int
	// PhysAddr is InvalidPhysAddr when the adapter has no HDMI link.
	PhysAddr PhysAddr
	// LogAddrs are the logical addresses on the adapter now, from any
	// program, with their OSDName.
	LogAddrs []LogAddr
	OSDName  string
}

// EventKind is the kind of an Event.
type EventKind int

const (
	// EventState is a change of the physical address or the logical
	// addresses. The first event after Open is the state then.
	EventState EventKind = 1
	// EventLost tells that the kernel dropped received messages: the
	// reader was too slow. Each Transmit that waits then fails with
	// ErrStatusLost.
	EventLost EventKind = 2
)

// Event is a change of the adapter.
type Event struct {
	Kind EventKind
	// PhysAddr and LogAddrMask are the state of an EventState. Bit n of
	// the mask is logical address n.
	PhysAddr    PhysAddr
	LogAddrMask uint16
	// Initial tells that the event is the state at the open.
	Initial bool
	// Lost is the number of messages of an EventLost.
	Lost uint32
}
