package atem

// FadeState is the fade to black state of one mix effect (command FtbS).
type FadeState struct {
	FullyBlack, InTransition bool
	FramesRemaining          uint8
}

// FadeAuto starts an auto fade to black on a mix effect (command FtbA).
// The first mix effect is 0. The fade goes to black, or back from black.
func FadeAuto(me uint8) Command {
	return Command{Name: "FtbA", Data: []byte{me, 0, 0, 0}}
}

// FadeRate sets the length of the fade to black of a mix effect, in
// frames (command FtbC).
func FadeRate(me, frames uint8) Command {
	return Command{Name: "FtbC", Data: []byte{1, me, frames, 0}}
}

// parseFadeState reads the data of an FtbS command.
func parseFadeState(data []byte) (me uint8, s FadeState, err error) {
	if len(data) < 4 {
		return 0, FadeState{}, short(Command{Name: "FtbS", Data: data}, 4)
	}
	return data[0], FadeState{
		FullyBlack:      data[1] == 1,
		InTransition:    data[2] == 1,
		FramesRemaining: data[3],
	}, nil
}

// parseFadeRate reads the data of an FtbP command.
func parseFadeRate(data []byte) (me, frames uint8, err error) {
	if len(data) < 2 {
		return 0, 0, short(Command{Name: "FtbP", Data: data}, 2)
	}
	return data[0], data[1], nil
}
