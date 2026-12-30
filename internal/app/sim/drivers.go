package sim

import (
	"github.com/danielbodart/tally/internal/app"
	"github.com/danielbodart/tally/internal/modules/cec"
	"github.com/danielbodart/tally/internal/modules/denon"
	"github.com/danielbodart/tally/internal/modules/ir"
)

// Drivers gives the drivers of the play-room modules that the room
// takes the place of. Each Denon of the config connects to the room's
// telnet server (see Listen), whatever its host. Each LIRC device of
// the config is the room's IR unit.
func (r *Room) Drivers() app.Drivers {
	return app.Drivers{
		Denon: denon.Options{Dial: func(_ string, _ int, log func(string)) denon.Conn {
			return denon.Net("127.0.0.1", r.Port(), log)
		}},
		CEC: cec.Options{Open: r.openBus},
		IR:  ir.Options{Open: r.openIR},
	}
}
