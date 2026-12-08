package completionreview

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Fixtures are assembled at run time so none is secret-shaped in source.
func TestRedactForReview_should_RemoveSecret_When_HeaderOrNameVaries(t *testing.T) {
	t.Parallel()
	secret := "Tr0ub4dor" + "Horse77"
	for name, in := range map[string]string{
		"authorization bearer": "Authorization: Bearer " + secret,
		"lowercase bearer":     "curl -H 'authorization: bearer " + secret + "'",
		"bare bearer":          "send bearer " + secret + " along",
		"pwd":                  "db pwd=" + secret + " host=x",
		"token next line":      "token:\n   " + secret,
		"api key next line":    "api_key =\n" + secret,
		"x-api-key header":     "X-Api-Key: " + secret,
	} {
		assert.NotContains(t, redactForReview(in), secret, name)
	}
	assert.Equal(t, strings.Repeat("plain words ", 3), redactForReview(strings.Repeat("plain words ", 3)))
}
