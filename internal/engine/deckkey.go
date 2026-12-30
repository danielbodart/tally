package engine

import (
	"time"

	"github.com/danielbodart/tally/look/view"
)

// deckKey is a key of the deck: a viewer of its model, at a place on a
// page.
type deckKey struct {
	model *keyModel
	deck  *deck
	i     int
	// endBusy ends the waiting ring of a busy state, or is nil.
	endBusy func()
}

var _ keyViewer = (*deckKey)(nil)

// newKey makes the key at place i of a page, for the key of a slot. It
// is nil when the slot has no key.
func (d *deck) newKey(i int, slot string) *deckKey {
	m := d.e.key(slot)
	if m == nil {
		return nil
	}
	k := &deckKey{model: m, deck: d, i: i}
	m.viewers = append(m.viewers, k)
	return k
}

// shown tells if the key is on the page that shows.
func (k *deckKey) shown() bool { return k.deck.keys[k.i] == k }

func (k *deckKey) draw() {
	if !k.shown() {
		return
	}
	k.followBusy()
	k.deck.drawKey(k.i, view.Key{Kind: view.KeyFace, Face: k.model.face(k.deck.holdOf(k.i))})
}

func (k *deckKey) wait(delay time.Duration) (end func()) {
	if !k.shown() {
		return func() {}
	}
	return k.deck.beginBusy(k.i, delay)
}

// followBusy laps the waiting ring while the state is busy, such as a
// camera that starts.
func (k *deckKey) followBusy() {
	switch busy := k.model.now.Busy; {
	case busy && k.endBusy == nil:
		k.endBusy = k.deck.beginBusy(k.i, 0)
	case !busy && k.endBusy != nil:
		k.endBusy()
		k.endBusy = nil
	}
}
