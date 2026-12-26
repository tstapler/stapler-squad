package movespec

// FallbackReason says why a move started from the handoff summary instead of
// resuming the carried conversation. It is a metric label and UI copy key.
type FallbackReason string

// Fallback reasons (closed set).
const (
	FallbackTranscriptTooLarge FallbackReason = "transcript_too_large"
	FallbackTranscriptMissing  FallbackReason = "transcript_missing"
	FallbackResumeNotFound     FallbackReason = "resume_not_found"
	FallbackProgramUnsupported FallbackReason = "program_unsupported"
	FallbackCLIVersionOlder    FallbackReason = "cli_version_older"
	// FallbackTranscriptNotLinked means the source had not recorded the session's conversation id
	// when it stopped, so there was no transcript to carry.
	FallbackTranscriptNotLinked FallbackReason = "transcript_not_linked"
)

// Valid reports whether r is one of the closed reasons.
func (r FallbackReason) Valid() bool {
	switch r {
	case FallbackTranscriptTooLarge, FallbackTranscriptMissing, FallbackResumeNotFound,
		FallbackProgramUnsupported, FallbackCLIVersionOlder, FallbackTranscriptNotLinked:
		return true
	}
	return false
}

// TranscriptMode is what the target reports at activation. It is never silent.
type TranscriptMode string

// Transcript modes.
const (
	TranscriptResumed         TranscriptMode = "resumed"
	TranscriptSummaryFallback TranscriptMode = "summary_fallback"
)
