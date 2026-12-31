package push

import (
	_ "embed"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/testutil/srctext"
)

//go:embed push_service.go
var pushServiceSource string

func TestPushClient_should_NotFollowARedirect(t *testing.T) {
	t.Parallel()
	var followed atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	t.Cleanup(target.Close)
	allowed := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusTemporaryRedirect))
	t.Cleanup(allowed.Close)

	resp, err := pushHTTPClient.Post(allowed.URL, "application/octet-stream", nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = resp.Body.Close() })

	assert.Equal(t, http.StatusTemporaryRedirect, resp.StatusCode)
	assert.False(t, followed.Load())
	assert.Contains(t, srctext.Uncommented(pushServiceSource), "options.HTTPClient = pushHTTPClient", "the send path must use it")
}
