package adminmisc

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/log"
)

func TestHandleSetPackage_ShouldApplyAuditCeiling_When_NameCoversAnAuditPackage(t *testing.T) {
	t.Cleanup(log.ClearAllPackageLevels)
	h := NewLogLevelHandler()

	for _, pkg := range []string{"server", "github.com/tstapler/stapler-squad/server/auth", "github.com/tstapler/stapler-squad/server"} {
		rec := postPackageLevel(t, h, `{"package":"`+pkg+`","level":"ERROR"}`)
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s=ERROR status = %d, want %d", pkg, rec.Code, http.StatusForbidden)
		}
	}
	if overrides := log.GetPackageLevels(); len(overrides) != 0 {
		t.Fatalf("expected no override to be applied, got %v", overrides)
	}
}

func TestHandleSetPackage_ShouldAcceptLevel_When_NameIsUnrelatedOrVerboseEnough(t *testing.T) {
	t.Cleanup(log.ClearAllPackageLevels)
	h := NewLogLevelHandler()

	for _, body := range []string{
		`{"package":"server","level":"DEBUG"}`,
		`{"package":"server","level":"WARNING"}`,
		`{"package":"server/services","level":"ERROR"}`,
		`{"package":"serv","level":"ERROR"}`,
		`{"package":"session","level":"FATAL"}`,
	} {
		if rec := postPackageLevel(t, h, body); rec.Code != http.StatusOK {
			t.Errorf("%s status = %d, want %d", body, rec.Code, http.StatusOK)
		}
	}
}

func TestHandleSet_ShouldRejectOversizedBody(t *testing.T) {
	before := log.GetRuntimeLevel()
	t.Cleanup(func() { log.SetRuntimeLevel(before) })
	body := `{"level":"` + strings.Repeat("x", maxPackageLevelBodyBytes) + `"}`
	rec := httptest.NewRecorder()
	NewLogLevelHandler().HandleSet(rec, httptest.NewRequest(http.MethodPost, "/api/debug/log-level", bytes.NewBufferString(body)))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}
}

func TestLogLevelHandlers_ShouldRejectBody_When_PaddedPastTheLimit(t *testing.T) {
	before := log.GetRuntimeLevel()
	t.Cleanup(func() { log.SetRuntimeLevel(before); log.ClearAllPackageLevels() })
	h := NewLogLevelHandler()
	padding := strings.Repeat(" ", maxPackageLevelBodyBytes)

	for name, call := range map[string]struct {
		handle http.HandlerFunc
		body   string
	}{
		"global":        {h.HandleSet, `{"level":"DEBUG"}`},
		"set package":   {h.HandleSetPackage, `{"package":"session","level":"DEBUG"}`},
		"clear package": {h.HandleClearPackage, `{"package":"session"}`},
	} {
		rec := httptest.NewRecorder()
		call.handle(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(call.body+padding)))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s status = %d, want %d", name, rec.Code, http.StatusBadRequest)
		}
	}
	if log.GetRuntimeLevel() != before || len(log.GetPackageLevels()) != 0 {
		t.Fatalf("rejected requests changed state: %v %v", log.GetRuntimeLevel(), log.GetPackageLevels())
	}
}

func postFrom(h *ClientLogHandler, remoteAddr string, entries int) int {
	body := `{"entries":[` + strings.TrimSuffix(strings.Repeat(`{"level":"warn","message":"m"},`, entries), ",") + `]}`
	req := httptest.NewRequest(http.MethodPost, "/api/client-logs", strings.NewReader(body))
	req.RemoteAddr = remoteAddr
	rec := httptest.NewRecorder()
	h.HandlePost(rec, req)
	return rec.Code
}

func TestClientLogHandler_ShouldBudgetEachPeerSeparately(t *testing.T) {
	h := NewClientLogHandler()
	for i := range 6 {
		if code := postFrom(h, "192.0.2.1:"+strconv.Itoa(1000+i), maxClientLogBatch); code != http.StatusNoContent {
			t.Fatalf("batch %d: status = %d", i, code)
		}
	}
	if code := postFrom(h, "192.0.2.1:2000", 1); code != http.StatusTooManyRequests {
		t.Fatalf("same peer over budget: status = %d, want 429", code)
	}
	if code := postFrom(h, "192.0.2.2:1000", 1); code != http.StatusNoContent {
		t.Fatalf("other peer: status = %d, want 204", code)
	}
}

func TestClientLogHandler_ShouldCapAllPeersTogether(t *testing.T) {
	h := NewClientLogHandler()
	accepted := 0
	for peer := 1; peer <= 20; peer++ {
		for range 6 {
			if postFrom(h, "192.0.2."+strconv.Itoa(peer)+":1", maxClientLogBatch) == http.StatusNoContent {
				accepted += maxClientLogBatch
			}
		}
	}
	if accepted != 1200 {
		t.Fatalf("accepted %d entries in one window, want 1200", accepted)
	}
}
