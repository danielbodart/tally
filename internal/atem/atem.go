// Package atem is a client of the Blackmagic ATEM switcher protocol (UDP
// port 9910), with the Go standard library only. It is written so that
// it can become a library of its own: no package state, no init work, a
// small API. Version 0 has the session layer and the fade to black
// commands that tally uses.
package atem

import (
	"context"
	"time"
)

// Port is the switcher's UDP port.
const Port = 9910

// Command is one protocol command: a 4-letter name and its data.
type Command struct {
	Name string
	Data []byte
}

// EventKind tells what happened.
type EventKind int

const (
	Connected EventKind = iota
	Disconnected
	// Received is a command from the switcher.
	Received
)

// Event is a change of the connection, or a command from the switcher.
type Event struct {
	Kind    EventKind
	Command Command
}

// Option changes a Client.
type Option func(*options)

type options struct {
	reconnectMin, reconnectMax time.Duration
}

// Client is a connection to one switcher. It connects and connects again
// by itself.
type Client struct{}

// Dial starts a client for a host. It returns at once.
func Dial(ctx context.Context, host string, opts ...Option) *Client {
	panic("atem.Dial: not implemented yet (unit U2)")
}

// Events gives the events in order. It closes after Close.
func (c *Client) Events() <-chan Event { panic("atem: not implemented yet (unit U2)") }

// Send sends commands and waits for the switcher's ack.
func (c *Client) Send(ctx context.Context, cmds ...Command) error {
	panic("atem: not implemented yet (unit U2)")
}

// Close disconnects.
func (c *Client) Close() error { panic("atem: not implemented yet (unit U2)") }

// FadeState is the fade to black state of one mix effect (command FtbS).
type FadeState struct {
	FullyBlack, InTransition bool
	FramesRemaining          uint8
}

// FadeAuto starts an auto fade to black on a mix effect (command FtbA).
func FadeAuto(me uint8) Command { panic("atem.FadeAuto: not implemented yet (unit U2)") }

// ParseFadeState reads the data of an FtbS command.
func ParseFadeState(data []byte) (me uint8, s FadeState, err error) {
	panic("atem.ParseFadeState: not implemented yet (unit U2)")
}
