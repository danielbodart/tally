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
	// from is when the ring that laps round the key started, or zero for
	// none.
	from time.Time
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
	f := k.model.face(k.deck.holdOf(k.i))
	k.followLap(f)
	k.deck.drawKey(k.i, view.Key{Kind: view.KeyFace, Face: f})
	k.deck.syncLaps()
}
