package engine

import (
	"github.com/danielbodart/tally/internal/face"
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/state"
)

// live is the live source: the first source of the config's "strip" whose
// "when" holds, or that has no "when". It is a fact of the room, so
// every surface shows the controls of the same source. Which of its
// controls show is for each surface to say.
type live struct {
	e *Engine
	// matched tells, for each source, that its "when" holds.
	matched []bool
	// src is the place of the live source in config.Strip.Sources, or -1.
	src int
	// to is the key whose press switches to its source now, or nil.
	to *keyModel
	// viewers run after src changed.
	viewers []func()
}

func newLive(e *Engine) *live {
	l := &live{e: e, src: -1}
	if e.cfg.Strip != nil {
		l.matched = make([]bool, len(e.cfg.Strip.Sources))
		l.src = l.pick()
	}
	return l
}

// start follows the "when" of each source.
func (l *live) start() {
	if l.e.cfg.Strip == nil {
		return
	}
	for n, src := range l.e.cfg.Strip.Sources {
		if !src.When.IsSet() {
			continue
		}
		l.e.watch(src.When.Source, func(st state.State) {
			l.matched[n] = st.Name == src.When.State
			if now := l.pick(); now != l.src {
				l.src = now
				for _, f := range l.viewers {
					f()
				}
			}
		})
	}
}

// pick gives the first source whose "when" holds, or that has none, else
// -1.
func (l *live) pick() int {
	for n, src := range l.e.cfg.Strip.Sources {
		if !src.When.IsSet() || l.matched[n] {
			return n
		}
	}
	return -1
}

// makes tells that a state of a key makes its source live.
func (l *live) makes(c *keyModel, s state.State) bool {
	if l.e.cfg.Strip == nil {
		return false
	}
	key, name := module.KeySource(c.name).Key(), face.SelectState(c.k.States, s)
	for _, src := range l.e.cfg.Strip.Sources {
		if src.When.IsSet() && src.When.Source.Key() == key && src.When.State == name {
			return true
		}
	}
	return false
}

// isLive tells that a key is live in a state.
func (l *live) isLive(c *keyModel, s state.State) bool {
	return face.SelectState(c.k.States, s) == face.LiveState || l.makes(c, s)
}

// isSource tells that a source is live by a state of this key.
func (l *live) isSource(c *keyModel) bool {
	if l.e.cfg.Strip == nil {
		return false
	}
	key := module.KeySource(c.name).Key()
	for _, src := range l.e.cfg.Strip.Sources {
		if src.When.IsSet() && src.When.Source.Key() == key {
			return true
		}
	}
	return false
}

// A press that switches to a source can make another one live for a
// moment: the receiver comes on with its last input, and gets the new
// input after that. So while the press runs, no other key takes a state
// that makes its source live. It keeps the state that it has, and takes
// the newest one at the end of the press. A source that is live already
// stays so until its own state changes.

// onTheWay tells that a key must not take a state yet.
func (l *live) onTheWay(c *keyModel, s state.State) bool {
	return l.to != nil && l.to != c && l.makes(c, s) && !l.makes(c, c.now)
}

// switchTo tells that the press of a key begins.
func (l *live) switchTo(c *keyModel) {
	if l.isSource(c) {
		l.to = c
		c.takeLater()
	}
}

// pressEnded tells that a press of a key ended, well or not.
func (l *live) pressEnded(c *keyModel) {
	if l.to != c || c.running > 0 {
		return
	}
	l.to = nil
	for _, k := range l.e.keys {
		k.takeLater()
	}
}
