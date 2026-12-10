package devtools

import (
	"errors"

	"github.com/tstapler/stapler-squad/session/cdp"
	"github.com/tstapler/stapler-squad/session/instance"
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

type fakeRetryMgr struct {
	cdp.CDPStreamManager
	port    int
	err     error
	retried int
}

func (f *fakeRetryMgr) Port() int    { return f.port }
func (f *fakeRetryMgr) Retry() error { f.retried++; return f.err }

func retryWith(t *testing.T, m *fakeRetryMgr) *httptest.ResponseRecorder {
	t.Helper()
	h := NewCDPRetryHandler(&fakeInstanceFinder{inst: newTestInstance(t)})
	h.managerOf = func(*instance.Instance) cdp.CDPStreamManager { return m }
	w := httptest.NewRecorder()
	h.ServeHTTP(w, retryReq())
	return w
}

func TestCDPRetryHandler_Success_Returns204AndCallsRetry(t *testing.T) {
	t.Parallel()
	m := &fakeRetryMgr{port: 9222}
	w := retryWith(t, m)
	assert.Equal(t, http.StatusNoContent, w.Code)
	assert.Equal(t, 1, m.retried)
}

func TestCDPRetryHandler_RetryError_Returns409(t *testing.T) {
	t.Parallel()
	w := retryWith(t, &fakeRetryMgr{port: 9222, err: errors.New("cdp: not started")})
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "not started")
}
