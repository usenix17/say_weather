package audio

// Engine holds shared audio state and starts the optional Kokoro TTS server.
type Engine struct {
	ConfirmTone []byte // short beep played after each accepted DTMF digit
}

// NewEngine creates an Engine and kicks off the Kokoro TTS server in the
// background (falls back to espeak-ng until the server is ready).
func NewEngine() (*Engine, error) {
	launchKokoro()
	return &Engine{
		// 80 ms confirmation beep at 440 Hz — subtle but audible.
		ConfirmTone: GenerateTick(440, 80),
	}, nil
}
