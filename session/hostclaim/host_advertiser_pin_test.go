package hostclaim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHostAdvertiser_build_should_CarrySignedPin_When_PinSourceIsSet(t *testing.T) {
	t.Parallel()
	self := fixedIdentity(t, srcHostID, 0)
	reg, err := NewHostRegistry(t.TempDir(), time.Hour)
	require.NoError(t, err)
	adv := NewHostAdvertiser(self, reg, []string{"203.0.113.5:8444"}, time.Hour)

	assert.Empty(t, adv.build(v2Now).TLSPin, "no pin source, no pin: the record stays v1-shaped")

	adv.SetTLSPin(func() string { return "" })
	assert.Empty(t, adv.build(v2Now).TLSPin, "a source with no pin yet keeps the v1 shape")

	adv.SetTLSPin(func() string { return examplePin })
	rec := adv.build(v2Now)
	assert.Equal(t, examplePin, rec.TLSPin)
	assert.True(t, rec.VerifyPin(), "the pin travels with its signature")
}
