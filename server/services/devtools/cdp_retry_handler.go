package devtools

// cdp_retry_handler.go implements POST /api/sessions/{id}/cdp-retry: restarts
// Chrome detection after the CDP manager gave up and went Unavailable.

import (
	"net/http"

	"github.com/tstapler/stapler-squad/session/cdp"
	"github.com/tstapler/stapler-squad/session/instance"
)

// CDPRetryHandler serves manual retry requests for Browser Passthrough (CDP).
type CDPRetryHandler struct {
	finder    InstanceFinder
	managerOf func(*instance.Instance) cdp.CDPStreamManager
}

// NewCDPRetryHandler creates a handler backed by the given InstanceFinder.
func NewCDPRetryHandler(finder InstanceFinder) *CDPRetryHandler {
	return &CDPRetryHandler{
		finder:    finder,
		managerOf: func(i *instance.Instance) cdp.CDPStreamManager { return i.Display().CDPManager() },
	}
}

// +http: POST /api/sessions/{id}/cdp-retry browser:cdp-retry
func (h *CDPRetryHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	inst := h.finder.FindInstance(r.PathValue("id"))
	if inst == nil {
		writeJSONError(w, http.StatusNotFound, "session not found")
		return
	}
	m := h.managerOf(inst)
	if m == nil || m.Port() == 0 {
		writeJSONError(w, http.StatusServiceUnavailable, "CDP not running for this session")
		return
	}
	if err := m.Retry(); err != nil {
		writeJSONError(w, http.StatusConflict, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
