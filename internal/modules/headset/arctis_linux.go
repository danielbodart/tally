package headset

import (
	"context"

	"github.com/danielbodart/tally/internal/driver/arctis"
)

// Linux gives the driver of Linux: the SteelSeries Arctis Nova 3X dongle
// over hidraw (see internal/driver/arctis). It is the only file of the
// module that imports the driver.
func Linux(log func(string)) Options {
	return Options{Dongle: linuxDongle{h: &arctis.Headset{Log: log}}}
}

type linuxDongle struct{ h *arctis.Headset }

// Watch reads the states of the driver in its own goroutine. It does not
// count as work: only the posts of tell do.
func (l linuxDongle) Watch(ctx context.Context, chatMix bool, tell func(State)) {
	ch := l.h.Changes(ctx, arctis.Options{ChatMix: chatMix})
	go func() {
		for s := range ch {
			tell(State{
				Present: s.Present, Connected: s.Connected, Battery: s.Battery,
				Charge: Charge(s.Charge), Mic: MicSwitch(s.Mic), Bluetooth: s.Bluetooth, ModeKnown: s.ModeKnown,
				Mix: ChatMix{Known: s.Mix.Known, Game: s.Mix.Game, Chat: s.Mix.Chat},
			})
		}
	}()
}
