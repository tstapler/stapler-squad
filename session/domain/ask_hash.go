package domain

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
)

// AskHash is the one hash behind every ask_owner stale check and dedup key.
// Parts are length-prefixed, so ("ab","c") and ("a","bc") differ.
func AskHash(domainTag string, parts ...string) string {
	h := sha256.New()
	for _, p := range append([]string{domainTag}, parts...) {
		var n [8]byte
		binary.BigEndian.PutUint64(n[:], uint64(len(p)))
		h.Write(n[:])
		h.Write([]byte(p))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// CriterionTextKey normalizes a criterion's text (case and whitespace), so a
// waiver or a "keep" survives cosmetic edits.
func CriterionTextKey(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

// CriterionTextHash is the stale check of a waive_criterion question.
func CriterionTextHash(text string) string { return AskHash("criterion", CriterionTextKey(text)) }

// ItemStatusHash is the stale check of an item_disposition question.
func ItemStatusHash(status string) string { return AskHash("status", status) }

// The plan files the owner reviews, in hash order. plan.md is required.
const (
	PlanHashRequiredFile = "plan.md"
	PlanHashOptionalFile = "validation.md"
	maxPlanHashFileBytes = 2 << 20
)

// ErrPlanNotHashable means the plan directory holds no readable regular plan.md,
// or a plan file is too large to hash whole.
var ErrPlanNotHashable = errors.New("plan cannot be hashed")

// PlanContentHash is the stale check of a plan_review question: plan.md and, when
// present, validation.md in the item's plan artifacts directory. Research files
// are not part of the plan. A symlinked plan file is refused: an agent writes this tree.
func PlanContentHash(dir fs.FS) (string, error) {
	entries, err := fs.ReadDir(dir, ".")
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPlanNotHashable, err)
	}
	regular := make(map[string]bool, len(entries))
	for _, e := range entries {
		regular[e.Name()] = e.Type().IsRegular()
	}
	if !regular[PlanHashRequiredFile] {
		return "", fmt.Errorf("%w: no regular %s", ErrPlanNotHashable, PlanHashRequiredFile)
	}
	var parts []string
	for _, name := range []string{PlanHashRequiredFile, PlanHashOptionalFile} {
		isRegular, present := regular[name]
		if !present {
			continue
		}
		if !isRegular {
			return "", fmt.Errorf("%w: %s is not a regular file", ErrPlanNotHashable, name)
		}
		content, err := readPlanFile(dir, name)
		if err != nil {
			return "", err
		}
		parts = append(parts, name, content)
	}
	return AskHash("plan", parts...), nil
}

func readPlanFile(dir fs.FS, name string) (string, error) {
	f, err := dir.Open(name)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPlanNotHashable, err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPlanHashFileBytes+1))
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrPlanNotHashable, err)
	}
	if len(b) > maxPlanHashFileBytes {
		return "", fmt.Errorf("%w: %s exceeds %d bytes", ErrPlanNotHashable, name, maxPlanHashFileBytes)
	}
	return string(b), nil
}
