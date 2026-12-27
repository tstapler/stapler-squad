package peertrust

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFingerprintDisplay_should_BeSixteenGroupsOfFourHex(t *testing.T) {
	t.Parallel()
	var key [32]byte
	for i := range key {
		key[i] = byte(i)
	}

	got := FingerprintOf(key[:]).Display()

	groups := strings.Split(got, " ")
	require.Len(t, groups, 16)
	for _, g := range groups {
		assert.Regexp(t, `^[0-9a-f]{4}$`, g)
	}
}

func TestParseFingerprint_should_RoundTripDisplay(t *testing.T) {
	t.Parallel()
	fp := FingerprintOf(keyFor(3))

	got, err := ParseFingerprint(strings.ToUpper(fp.Display()))

	require.NoError(t, err)
	assert.True(t, fp.Equal(got))
}

func TestParseFingerprint_should_Reject_When_WrongLengthOrNonHex(t *testing.T) {
	t.Parallel()
	for _, in := range []string{"", "00", strings.Repeat("0", 63), strings.Repeat("0", 65), strings.Repeat("g", 64)} {
		_, err := ParseFingerprint(in)
		require.Error(t, err, in)
	}
}

// The fingerprint is the full 256 bits; no shorter code may be derived from a key (ADR-001).
func TestPackage_should_ExposeNoShortCodeOrNumericCodeDerivation(t *testing.T) {
	t.Parallel()
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	banned := []string{"shortcode", "numericcode", "pincode", "sas"}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), e.Name(), nil, 0)
		require.NoError(t, err)
		ast.Inspect(f, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok || !id.IsExported() {
				return true
			}
			low := strings.ToLower(id.Name)
			for _, b := range banned {
				assert.NotEqual(t, b, low, "%s exports %s", e.Name(), id.Name)
				if b != "sas" {
					assert.NotContains(t, low, b, "%s exports %s", e.Name(), id.Name)
				}
			}
			return true
		})
	}
}
