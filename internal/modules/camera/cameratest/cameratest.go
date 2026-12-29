// Package cameratest holds the fake use of a camera for the camera
// module, for the tests of the wiring.
package cameratest

import (
	"context"
	"sync"

	"github.com/danielbodart/tally/internal/modules/camera"
)

// Cameras is a fake of the programs that use a camera: the test sets
// the use of each device.
type Cameras struct {
	mu   sync.Mutex
	subs map[string][]chan camera.Use
}

// NewCameras gives a Cameras with no use.
func NewCameras() *Cameras { return &Cameras{subs: map[string][]chan camera.Use{}} }

// Changes sends the zero use first, as the driver does for a camera
// that is not there, and then each use that Set gives.
func (c *Cameras) Changes(ctx context.Context, device string) <-chan camera.Use {
	ch := make(chan camera.Use)
	c.mu.Lock()
	c.subs[device] = append(c.subs[device], ch)
	c.mu.Unlock()
	go func() {
		<-ctx.Done()
		c.mu.Lock()
		defer c.mu.Unlock()
		for i, s := range c.subs[device] {
			if s == ch {
				c.subs[device] = append(c.subs[device][:i], c.subs[device][i+1:]...)
				close(ch)
				return
			}
		}
	}()
	return ch
}

// Set sends a use to each reader of the device, and waits until they
// took it. The channel has no buffer, and Set sends the use two times:
// a reader takes the second one only after it acted on the first.
func (c *Cameras) Set(device string, u camera.Use) {
	c.mu.Lock()
	subs := append([]chan camera.Use(nil), c.subs[device]...)
	c.mu.Unlock()
	for _, ch := range subs {
		ch <- u
		ch <- u
	}
}
