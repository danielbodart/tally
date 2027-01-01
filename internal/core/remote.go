package core

// Caps are the abilities of a surface.
type Caps struct {
	Touch   bool // a touchscreen that also reports a finger while it moves
	Vibrate bool
	Tilt    bool // a sensor that tells how a person holds it
}

// Has tells if a surface with these abilities has all that needs has.
func (c Caps) Has(needs Caps) bool {
	return (c.Touch || !needs.Touch) && (c.Vibrate || !needs.Vibrate) && (c.Tilt || !needs.Tilt)
}

// The Linux codes of some keys of a remote.
const (
	KeyUp          uint16 = 103
	KeyLeft        uint16 = 105
	KeyRight       uint16 = 106
	KeyDown        uint16 = 108
	KeyMenu        uint16 = 139
	KeyExit        uint16 = 174
	KeyPlay        uint16 = 207
	KeyOK          uint16 = 352
	KeyGuide       uint16 = 395
	KeyPower       uint16 = 116
	KeyPause       uint16 = 119
	KeyStop        uint16 = 128
	KeyForward     uint16 = 159
	KeyRecord      uint16 = 167
	KeyRewind      uint16 = 168
	KeyBack        uint16 = 412
	KeyDVR         uint16 = 389
	KeyHome        uint16 = 102
	KeyInfo        uint16 = 358
	KeyRed         uint16 = 398
	KeyGreen       uint16 = 399
	KeyYellow      uint16 = 400
	KeyBlue        uint16 = 401
	KeyChannelUp   uint16 = 402
	KeyChannelDown uint16 = 403
)

// HardKey is a key of a remote: its name in the config, and its Linux code.
type HardKey struct {
	Name string
	Code uint16
}

// HardKeys are the keys that a remote can have.
var HardKeys = []HardKey{
	{"power", KeyPower}, {"up", KeyUp}, {"down", KeyDown}, {"left", KeyLeft}, {"right", KeyRight}, {"ok", KeyOK},
	{"back", KeyBack}, {"exit", KeyExit}, {"home", KeyHome}, {"menu", KeyMenu}, {"info", 358},
	{"volumeUp", 115}, {"volumeDown", 114}, {"mute", 113}, {"channelUp", 402}, {"channelDown", 403},
	{"play", KeyPlay}, {"pause", KeyPause}, {"stop", KeyStop}, {"record", KeyRecord}, {"rewind", KeyRewind}, {"forward", KeyForward},
	{"red", 398}, {"green", 399}, {"yellow", 400}, {"blue", 401}, {"star", 364}, {"guide", KeyGuide}, {"dvr", KeyDVR},
}
