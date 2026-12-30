package engine

import "github.com/danielbodart/tally/internal/state"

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
