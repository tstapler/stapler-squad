package hostclaim

import (
	"encoding/json"
	"time"
)

// pinSigningPayload is what PinSignature covers: a versioned payload that adds the pin to the
// original signed fields, so the pin cannot be swapped without the host key.
func (r AdvertisementRecord) pinSigningPayload() []byte {
	payload := struct {
		Version           string    `json:"version"`
		HostIdentity      HostID    `json:"host_identity"`
		AdvertisedAddress []string  `json:"advertised_address"`
		AdvertisedAt      time.Time `json:"advertised_at"`
		TLSPin            string    `json:"tls_pin"`
	}{"advertisement-pin-v2", r.HostIdentity, r.AdvertisedAddress, r.AdvertisedAt, r.TLSPin}
	data, _ := json.Marshal(payload) // only strings, a HostID and a time.Time: cannot fail
	return data
}

// BuildAdvertisementWithPin is BuildAdvertisement plus the signed TLS leaf pin.
func BuildAdvertisementWithPin(identity HostIdentity, addresses []string, at time.Time, tlsPin string) AdvertisementRecord {
	record := BuildAdvertisement(identity, addresses, at)
	record.TLSPin = tlsPin
	record.PinSignature = identity.Sign(record.pinSigningPayload())
	return record
}

// VerifyPin reports whether the record carries a pin whose signature verifies under PublicKey.
func (r AdvertisementRecord) VerifyPin() bool {
	if r.TLSPin == "" || len(r.PinSignature) == 0 {
		return false
	}
	return VerifyAdvertisement(r.PublicKey, r.pinSigningPayload(), r.PinSignature)
}
