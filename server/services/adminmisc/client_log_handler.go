package adminmisc

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tstapler/stapler-squad/log"
)

const (
	maxClientLogBodyBytes   = 256 << 10
	maxClientLogBatch       = 100
	maxClientLogFieldLen    = 4 << 10
	clientLogBudgetPerMin   = 600  // per peer IP
	clientLogTotalPerMin    = 1200 // two full peers: one cannot spend it all, log growth at most doubles
	clientLogBudgetInterval = time.Minute
)

// ClientLogEntry is one browser console record. Only warn and error are accepted.
type ClientLogEntry struct {
	Level   string `json:"level"`
	Message string `json:"message"`
	Stack   string `json:"stack,omitempty"`
	URL     string `json:"url,omitempty"`
	TimeMs  int64  `json:"timeMs,omitempty"`
}

type clientLogRequest struct {
	WindowID  string           `json:"windowId"`
	SessionID string           `json:"sessionId,omitempty"`
	UserAgent string           `json:"userAgent,omitempty"`
	Entries   []ClientLogEntry `json:"entries"`
}

// ClientLogHandler writes browser console warn/error records into the server log, interleaved
// with server records and tagged source=client, so a UI bug can be correlated with the
// server-side stream events around it.
type ClientLogHandler struct {
	mu          sync.Mutex
	windowStart time.Time
	total       int
	perPeer     map[string]int // reset each window; holds at most clientLogTotalPerMin keys
	now         func() time.Time
}

func NewClientLogHandler() *ClientLogHandler { return &ClientLogHandler{now: time.Now} }

func (h *ClientLogHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/client-logs", h.HandlePost)
}

// allow enforces a per-minute budget per peer, under a total that keeps a runaway
// console loop from flooding the log.
func (h *ClientLogHandler) allow(peer string, n int) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if now := h.now(); now.Sub(h.windowStart) >= clientLogBudgetInterval {
		h.windowStart, h.total, h.perPeer = now, 0, map[string]int{}
	}
	if n == 0 {
		return true
	}
	if h.perPeer[peer]+n > clientLogBudgetPerMin || h.total+n > clientLogTotalPerMin {
		return false
	}
	h.perPeer[peer] += n
	h.total += n
	return true
}

// peerHost is the socket peer without its port. Forwarding headers are client-supplied,
// so callers behind one proxy share a budget.
func peerHost(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}

// stripQuery drops the query string and fragment, which can carry tokens or ids.
func stripQuery(u string) string {
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		return u[:i]
	}
	return u
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	for max > 0 && !utf8.RuneStart(s[max]) { // don't cut a multi-byte rune in half
		max--
	}
	return s[:max] + "…[truncated]"
}

func (h *ClientLogHandler) HandlePost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxClientLogBodyBytes)
	var req clientLogRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return
	}
	if len(req.Entries) > maxClientLogBatch {
		req.Entries = req.Entries[:maxClientLogBatch]
	}
	// Only warn/error are logged, so only they may spend the budget.
	accepted := req.Entries[:0]
	for _, e := range req.Entries {
		if e.Level == "warn" || e.Level == "error" {
			accepted = append(accepted, e)
		}
	}
	req.Entries = accepted
	if !h.allow(peerHost(r.RemoteAddr), len(req.Entries)) {
		http.Error(w, "client log budget exceeded", http.StatusTooManyRequests)
		return
	}
	for _, e := range req.Entries {
		fields := []any{
			"source", "client",
			"window", truncate(req.WindowID, 64),
			"session", truncate(req.SessionID, 128),
			"url", truncate(stripQuery(e.URL), 512),
			"user_agent", truncate(req.UserAgent, 256),
		}
		if e.TimeMs > 0 {
			fields = append(fields, "client_time", time.UnixMilli(e.TimeMs).Format(time.RFC3339Nano))
		}
		if e.Stack != "" {
			fields = append(fields, "stack", truncate(e.Stack, maxClientLogFieldLen))
		}
		msg := truncate(e.Message, maxClientLogFieldLen)
		switch e.Level {
		case "error":
			log.Error(msg, fields...)
		case "warn":
			log.Warn(msg, fields...)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}
