package streamdeck

import (
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// fake is a Transport for tests. The test gives input reports with put
// and fail; the fake keeps every write and feature report.
type fake struct {
	reads  chan read
	closed chan struct{}
	once   sync.Once
	nRead  atomic.Int64

	mu       sync.Mutex
	writes   [][]byte
	features [][]byte
	get      map[byte][]byte
	writeErr error
	log      []string // "w" for a write, "f" for a feature report
}

type read struct {
	b   []byte
	err error
}

func newFake() *fake {
	return &fake{reads: make(chan read), closed: make(chan struct{}), get: map[byte][]byte{}}
}

func (f *fake) Read() ([]byte, error) {
	select {
	case r := <-f.reads:
		f.nRead.Add(1)
		return r.b, r.err
	case <-f.closed:
		return nil, os.ErrClosed
	}
}

// put gives one input report to Read. It blocks until Read takes it.
func (f *fake) put(b []byte) { f.reads <- read{b: b} }

// fail makes Read give err, as an unplug does.
func (f *fake) fail(err error) { f.reads <- read{err: err} }

func (f *fake) Write(r []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return f.writeErr
	}
	f.writes = append(f.writes, append([]byte(nil), r...))
	f.log = append(f.log, "w")
	return nil
}

func (f *fake) GetFeature(id byte) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	b, ok := f.get[id]
	if !ok {
		return nil, errors.New("no such report")
	}
	return b, nil
}

func (f *fake) SetFeature(r []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writeErr != nil {
		return f.writeErr
	}
	f.features = append(f.features, append([]byte(nil), r...))
	f.log = append(f.log, "f")
	return nil
}

func (f *fake) Close() error {
	f.once.Do(func() { close(f.closed) })
	return nil
}

func (f *fake) snapshot() (writes, features [][]byte, log []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.writes...), append([][]byte(nil), f.features...), append([]string(nil), f.log...)
}

// ticker gives times one millisecond apart, from a fixed start.
func ticker() func() time.Time {
	var mu sync.Mutex
	t := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	return func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		t = t.Add(time.Millisecond)
		return t
	}
}
