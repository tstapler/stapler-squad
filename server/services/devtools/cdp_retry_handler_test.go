package devtools

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func retryReq() *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/api/sessions/s1/cdp-retry", nil)
	r.SetPathValue("id", "s1")
	return r
}

func TestCDPRetryHandler_SessionNotFound_Returns404(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	NewCDPRetryHandler(&fakeInstanceFinder{}).ServeHTTP(w, retryReq())
	assert.Equal(t, http.StatusNotFound, w.Code)
}

func TestCDPRetryHandler_NoCDPPort_Returns503(t *testing.T) {
	t.Parallel()
	w := httptest.NewRecorder()
	NewCDPRetryHandler(&fakeInstanceFinder{inst: newTestInstance(t)}).ServeHTTP(w, retryReq())
	assert.Equal(t, http.StatusServiceUnavailable, w.Code)
}
