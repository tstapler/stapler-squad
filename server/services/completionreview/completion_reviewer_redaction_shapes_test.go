package completionreview

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// Fixtures are assembled at run time so none is secret-shaped in source.
func TestRedactForReview_should_RemoveSecret_When_ShapeVaries(t *testing.T) {
	t.Parallel()
	tail := strings.Repeat("Ab3dEf9h", 5)
	secret := "S3cr3t" + "Value99"
	for name, tc := range map[string]struct{ in, gone string }{
		"pgp block":           {"-----BEGIN PGP " + "PRIVATE KEY BLOCK-----\n" + tail + "\n-----END PGP PRIVATE KEY BLOCK-----", tail},
		"headerless key body": {"key:\nMII" + tail + "\n" + tail, tail},
		"gitlab":              {"glpat-" + tail[:20], tail[:20]},
		"google":              {"AIza" + tail[:35], tail[:35]},
		"aws session":         {"ASIA" + strings.Repeat("Q7", 8), strings.Repeat("Q7", 8)},
		"prefixed github":     {"tok_ghp_" + tail[:36], tail[:36]},
		"cookie":              {"Cookie: session=" + secret + "; a=b", secret},
		"name with suffix":    {"client_secret_value = " + secret, secret},
		"next line":           {"password:\n  " + secret, secret},
		"url token":           {"https://" + secret + "@host.example/x", secret},
		"url password with @": {"https://u:pa@" + secret + "@host.example/x", secret},
	} {
		assert.NotContains(t, redactForReview(tc.in), tc.gone, name)
	}
	assert.Equal(t, "see https://host.example/a@b and the docs", redactForReview("see https://host.example/a@b and the docs"))
}
