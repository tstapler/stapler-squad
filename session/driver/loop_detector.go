package driver

import (
	"crypto/sha256"
	"encoding/hex"
)

// ActionFingerprint hashes one action together with its observation, so the same
// call that now returns something different does not count as a repeat.
func ActionFingerprint(toolName, inputJSON, observation string) string {
	h := sha256.New()
	for _, part := range []string{toolName, inputJSON, observation} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// IsIdenticalActionLoop reports whether the newest `threshold` fingerprints are
// all equal. fingerprints are oldest first. threshold <= 0 never trips.
func IsIdenticalActionLoop(fingerprints []string, threshold int) bool {
	return trailingRepeats(fingerprints, threshold)
}

// IsIdenticalErrorLoop reports whether the newest `threshold` error strings are
// all equal and non-empty. errors are oldest first. threshold <= 0 never trips.
func IsIdenticalErrorLoop(errorTexts []string, threshold int) bool {
	if threshold <= 0 || len(errorTexts) < threshold {
		return false
	}
	return errorTexts[len(errorTexts)-1] != "" && trailingRepeats(errorTexts, threshold)
}

// IsPingPongLoop reports whether the newest `threshold` fingerprints alternate
// strictly between two distinct values (A,B,A,B,...). A threshold below 4 is
// too short to tell a ping-pong from coincidence and never trips.
func IsPingPongLoop(fingerprints []string, threshold int) bool {
	if threshold < 4 || len(fingerprints) < threshold {
		return false
	}
	w := fingerprints[len(fingerprints)-threshold:]
	if w[0] == w[1] {
		return false
	}
	for i := 2; i < len(w); i++ {
		if w[i] != w[i-2] {
			return false
		}
	}
	return true
}

func trailingRepeats(items []string, threshold int) bool {
	if threshold <= 0 || len(items) < threshold {
		return false
	}
	w := items[len(items)-threshold:]
	for _, x := range w[1:] {
		if x != w[0] {
			return false
		}
	}
	return true
}
