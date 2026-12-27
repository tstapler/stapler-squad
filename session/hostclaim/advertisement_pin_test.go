package hostclaim

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const examplePin = "3f9a1c5e7b2d4f60a8b9c0d1e2f3a4b5c6d7e8f90a1b2c3d4e5f6a7b8c9d0e1f"

// legacyAdvertisement is the record shape and signing payload of the release before tls_pin.
type legacyAdvertisement struct {
	HostIdentity      HostID    `json:"host_identity"`
	AdvertisedAddress []string  `json:"advertised_address"`
	AdvertisedAt      time.Time `json:"advertised_at"`
	PublicKey         []byte    `json:"public_key"`
	Signature         []byte    `json:"signature"`
}

func (l legacyAdvertisement) verifies() bool {
	payload, _ := json.Marshal(struct {
		HostIdentity      HostID    `json:"host_identity"`
		AdvertisedAddress []string  `json:"advertised_address"`
		AdvertisedAt      time.Time `json:"advertised_at"`
	}{l.HostIdentity, l.AdvertisedAddress, l.AdvertisedAt})
	return VerifyAdvertisement(l.PublicKey, payload, l.Signature)
}

func TestBuildAdvertisementWithPin_should_StillVerifyForAV1OnlyPeer(t *testing.T) {
	t.Parallel()
	id := fixedIdentity(t, srcHostID, 0)
	rec := BuildAdvertisementWithPin(id, []string{"203.0.113.5:8444"}, v2Now, examplePin)
	wire, err := json.Marshal(rec)
	require.NoError(t, err)

	var old legacyAdvertisement
	require.NoError(t, json.Unmarshal(wire, &old), "a v1-only peer ignores the unknown fields")

	assert.True(t, old.verifies(), "the original signature is unchanged")
	assert.True(t, rec.Verify())
	assert.True(t, rec.VerifyPin())
}

func TestAdvertise_should_StoreSignedPin_When_PinSignatureVerifies(t *testing.T) {
	t.Parallel()
	id := fixedIdentity(t, srcHostID, 0)
	reg, err := NewHostRegistryWithClock(t.TempDir(), time.Hour, fixedClock{v2Now})
	require.NoError(t, err)

	_, accepted, err := reg.Advertise(BuildAdvertisementWithPin(id, []string{"203.0.113.5:8444"}, v2Now, examplePin))

	require.NoError(t, err)
	require.True(t, accepted)
	entry, ok := reg.Lookup(id.ID)
	require.True(t, ok)
	assert.Equal(t, examplePin, entry.TLSPin)
}

func TestAdvertise_should_KeepStoredPin_When_V1AdvertisementOmitsIt(t *testing.T) {
	t.Parallel()
	id := fixedIdentity(t, srcHostID, 0)
	reg, err := NewHostRegistryWithClock(t.TempDir(), time.Hour, fixedClock{v2Now})
	require.NoError(t, err)
	_, _, err = reg.Advertise(BuildAdvertisementWithPin(id, []string{"203.0.113.5:8444"}, v2Now, examplePin))
	require.NoError(t, err)

	_, accepted, err := reg.Advertise(BuildAdvertisement(id, []string{"203.0.113.6:8444"}, v2Now.Add(time.Minute)))

	require.NoError(t, err)
	require.True(t, accepted)
	entry, _ := reg.Lookup(id.ID)
	assert.Equal(t, examplePin, entry.TLSPin, "a re-advertisement without a pin does not erase it")
	assert.Equal(t, []string{"203.0.113.6:8444"}, entry.AdvertisedAddress)
}

func TestAdvertise_should_IgnorePin_When_PinSignatureDoesNotCover_It(t *testing.T) {
	t.Parallel()
	id := fixedIdentity(t, srcHostID, 0)
	reg, err := NewHostRegistryWithClock(t.TempDir(), time.Hour, fixedClock{v2Now})
	require.NoError(t, err)
	_, _, err = reg.Advertise(BuildAdvertisementWithPin(id, []string{"203.0.113.5:8444"}, v2Now, examplePin))
	require.NoError(t, err)
	tampered := BuildAdvertisementWithPin(id, []string{"203.0.113.5:8444"}, v2Now.Add(time.Minute), examplePin)
	tampered.TLSPin = "00" + examplePin[2:]

	_, accepted, err := reg.Advertise(tampered)

	require.NoError(t, err)
	require.True(t, accepted, "the v1 signature is still valid")
	entry, _ := reg.Lookup(id.ID)
	assert.Equal(t, examplePin, entry.TLSPin, "an unsigned pin change is not stored")
}

func TestVerifyPin_should_BeFalse_When_NoPinCarried(t *testing.T) {
	t.Parallel()
	rec := BuildAdvertisement(fixedIdentity(t, srcHostID, 0), []string{"203.0.113.5:8444"}, v2Now)

	assert.False(t, rec.VerifyPin())
}
