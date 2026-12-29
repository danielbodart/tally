package module

import "context"

// Events is a module that gives one topic from a stream of events: each
// value on the channel fires the topic. The stream starts at the mount,
// so only when the config uses the topic, and ends at the stop.
//
// TODO(step 4, step 5): the media and audio modules give the "player"
// and "audio" topics, and this adapter goes.
func Events(topic string, open func(ctx context.Context) <-chan struct{}) Module {
	return events{topic: topic, open: open}
}

type events struct {
	topic string
	open  func(ctx context.Context) <-chan struct{}
}

func (m events) Name() string     { return m.topic }
func (m events) Section() Section { return Section{} }

func (m events) Mount(h Host, _ any) func() {
	fire := h.Topic(m.topic)
	ctx, cancel := context.WithCancel(context.Background())
	ch := m.open(ctx)
	// The reader is the source's own goroutine: it does not count as
	// work, only its fires do.
	go func() {
		for range ch {
			fire()
		}
	}()
	return cancel
}
