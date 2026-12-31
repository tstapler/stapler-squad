package movespec

// ProgramKind names the agent program a session runs. A bundle carries this enum
// instead of the program or launch-command text, so the target chooses its own
// command and a hostile bundle cannot smuggle one in.
type ProgramKind string

// Program kinds a bundle may name.
const (
	ProgramClaude   ProgramKind = "claude"
	ProgramPi       ProgramKind = "pi"
	ProgramGemini   ProgramKind = "gemini"
	ProgramOpencode ProgramKind = "opencode"
	ProgramAgy      ProgramKind = "agy"
	// ProgramUnsupported is what the exporter writes for a custom or unknown
	// program; the move is refused before any bundle is built.
	ProgramUnsupported ProgramKind = "unsupported"
)

// Valid reports whether k is one of the closed kinds (including ProgramUnsupported).
func (k ProgramKind) Valid() bool {
	switch k {
	case ProgramClaude, ProgramPi, ProgramGemini, ProgramOpencode, ProgramAgy, ProgramUnsupported:
		return true
	}
	return false
}

// Movable reports whether a session of this kind can be moved at all.
func (k ProgramKind) Movable() bool { return k.Valid() && k != ProgramUnsupported }

// CarriesClaudeTranscript reports whether the kind has a Claude conversation transcript
// that the bundle can carry; other kinds take the summary-restart path.
func (k ProgramKind) CarriesClaudeTranscript() bool { return k == ProgramClaude }

// RequireMovable returns ErrUnsupportedProgram unless the kind can be moved.
func (k ProgramKind) RequireMovable() error {
	if !k.Movable() {
		return ErrUnsupportedProgram
	}
	return nil
}
