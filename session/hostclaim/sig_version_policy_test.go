package hostclaim

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSigVersionPolicy_should_RequireV2_When_PathIsAMovePath(t *testing.T) {
	t.Parallel()
	p := NewSigVersionPolicy(map[string]int{SessionFederationEndpointPath: 1, preparePath: 2})

	assert.Equal(t, 1, p.MinVersion(SessionFederationEndpointPath))
	assert.Equal(t, 2, p.MinVersion(preparePath))
}

func TestSigVersionPolicy_should_FailClosedToV2_When_PathUnknown(t *testing.T) {
	t.Parallel()
	p := NewSigVersionPolicy(map[string]int{SessionFederationEndpointPath: 1})

	assert.Equal(t, 2, p.MinVersion("/internal/never-heard-of-it"))
}

func TestDefaultSigVersionPolicy_should_KeepFederationOnV1AndEveryMovePathOnV2(t *testing.T) {
	t.Parallel()
	p := DefaultSigVersionPolicy()

	assert.Equal(t, 1, p.MinVersion(SessionFederationEndpointPath))
	assert.Equal(t, 1, p.MinVersion(SessionFederationTerminalPath))
	for _, path := range []string{PeerPairPath, "/internal/session-move/prepare", "/internal/session-move/chunk", "/internal/session-move/anything-new"} {
		assert.Equal(t, 2, p.MinVersion(path), path)
	}
}

func TestSigVersionPolicyCheck_should_ReturnDowngrade426_When_V1HitsV2Path(t *testing.T) {
	t.Parallel()
	p := NewSigVersionPolicy(map[string]int{SessionFederationEndpointPath: 1, preparePath: 2})

	err := p.Check(preparePath, http.Header{})

	require.NotNil(t, err)
	assert.Equal(t, ReasonDowngrade, err.Reason)
	assert.Equal(t, http.StatusUpgradeRequired, err.Status)
}

func TestSigVersionPolicyCheck_should_Pass_When_VersionMeetsMinimum(t *testing.T) {
	t.Parallel()
	p := NewSigVersionPolicy(map[string]int{SessionFederationEndpointPath: 1, preparePath: 2})
	v2 := http.Header{}
	v2.Set(SigVersionHeader, "2")

	assert.Nil(t, p.Check(preparePath, v2))
	assert.Nil(t, p.Check(SessionFederationEndpointPath, http.Header{}), "a missing header is v1, which a v1 path accepts")
	assert.Nil(t, p.Check(SessionFederationEndpointPath, v2))
}

func TestSigVersionPolicyCheck_should_RejectUnknownVersion(t *testing.T) {
	t.Parallel()
	p := DefaultSigVersionPolicy()
	h := http.Header{}
	h.Set(SigVersionHeader, "3")

	err := p.Check(preparePath, h)

	require.NotNil(t, err)
	assert.Equal(t, ReasonMalformed, err.Reason)
}
