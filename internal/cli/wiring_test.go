package cli

import (
	"github.com/danielbodart/tally/internal/module"
	"github.com/danielbodart/tally/internal/modules/atem"
	"github.com/danielbodart/tally/internal/modules/audio"
	"github.com/danielbodart/tally/internal/modules/camera"
	"github.com/danielbodart/tally/internal/modules/command"
	"github.com/danielbodart/tally/internal/modules/display"
	"github.com/danielbodart/tally/internal/modules/headset"
	"github.com/danielbodart/tally/internal/modules/ir"
	"github.com/danielbodart/tally/internal/modules/media"
	"github.com/danielbodart/tally/internal/surface"
)

// parts are the drivers of the test wiring. The zero value has none.
type parts struct {
	command command.Options
	atem    atem.Options
	camera  camera.Options
	audio   audio.Options
	headset headset.Options
	media   media.Options
	display display.Options
	ir      ir.Options
	decks   surface.Opener
	close   func()
}

// testSystem is the wiring of the tests: every standard module, in the
// order of internal/app (its TestWiringOrder pins the same order), with
// the drivers of p.
func testSystem(p parts) System {
	return System{
		Modules: []module.Module{
			command.New(p.command),
			atem.New(p.atem),
			camera.New(p.camera),
			audio.New(p.audio),
			headset.New(p.headset),
			media.New(p.media),
			display.New(p.display),
			ir.New(p.ir),
		},
		Decks: p.decks,
		Close: p.close,
	}
}
