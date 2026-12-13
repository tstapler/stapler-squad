package tagging

import "fmt"

// ErrDuplicateTag is returned when adding a tag that already exists.
type ErrDuplicateTag struct {
	Tag string
}

func (e ErrDuplicateTag) Error() string {
	return fmt.Sprintf("duplicate tag: %q", e.Tag)
}

// ErrTagTooLong is returned when a tag exceeds the maximum length.
type ErrTagTooLong struct {
	Tag    string
	MaxLen int
}

func (e ErrTagTooLong) Error() string {
	return fmt.Sprintf("tag %q exceeds maximum length %d", e.Tag, e.MaxLen)
}

// MaxTagLength is the maximum allowed length for a single tag.
const MaxTagLength = 50

// MaxTagCount is the maximum number of tags allowed per session.
const MaxTagCount = 100

// ErrTooManyTags is returned when setting more tags than MaxTagCount allows.
type ErrTooManyTags struct {
	Count    int
	MaxCount int
}

func (e ErrTooManyTags) Error() string {
	return fmt.Sprintf("too many tags: %d (maximum is %d)", e.Count, e.MaxCount)
}
