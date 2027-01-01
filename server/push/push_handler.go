package push

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"

	"github.com/tstapler/stapler-squad/log"
)

// PushHandler handles HTTP endpoints for push notifications
type PushHandler struct {
	pushService *PushService
	registrar   func(*http.Request) Registration
}

// NewPushHandler creates a new push notification handler
func NewPushHandler(pushService *PushService) *PushHandler {
	return &PushHandler{
		pushService: pushService,
	}
}

// SetRegistrar says who is behind a subscribe request. Unset, rows carry no Registration.
func (h *PushHandler) SetRegistrar(registrar func(*http.Request) Registration) {
	h.registrar = registrar
}

// decodeJSON reads a JSON body. With the checks on it must be small and declared as JSON,
// which keeps cross-site form posts out.
func (h *PushHandler) decodeJSON(w http.ResponseWriter, r *http.Request, into any) error {
	if !h.pushService.checksOn() {
		return json.NewDecoder(r.Body).Decode(into)
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("content type must be application/json")
	}
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, maxSubscribeBodySize)).Decode(into)
}

// RegisterRoutes registers the HTTP endpoints for push notifications
func (h *PushHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/push/vapid-key", h.handleGetVapidKey)
	mux.HandleFunc("/api/push/subscribe", h.handleSubscribe)
	mux.HandleFunc("/api/push/unsubscribe", h.handleUnsubscribe)
}

// handleGetVapidKey returns the VAPID public key for client-side subscription
func (h *PushHandler) handleGetVapidKey(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	_, _ = w.Write([]byte(h.pushService.GetVapidPublicKey()))
}

// handleSubscribe handles push subscription requests
func (h *PushHandler) handleSubscribe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var sub PushSubscription
	if err := h.decodeJSON(w, r, &sub); err != nil {
		log.Warn("failed to decode push subscription", "err", err)
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	if h.pushService.checksOn() && (sub.Keys.P256dh == "" || sub.Keys.Auth == "") {
		http.Error(w, "Subscription keys are required", http.StatusBadRequest)
		return
	}
	var from Registration
	if h.registrar != nil {
		from = h.registrar(r)
	}

	subID, err := h.pushService.Register(sub, from)
	if err != nil {
		log.Warn("push subscription refused", "err", err)
		status := http.StatusBadRequest
		if errors.Is(err, errTooManySubscriptions) {
			status = http.StatusConflict
		}
		http.Error(w, err.Error(), status)
		return
	}
	log.Info("new push subscription registered", "sub_id_prefix", subID[:8])

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"subscriptionId": subID,
	})
}

// handleUnsubscribe handles push unsubscription requests
func (h *PushHandler) handleUnsubscribe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Endpoint string `json:"endpoint"`
	}
	if err := h.decodeJSON(w, r, &req); err != nil {
		log.Error("failed to decode unsubscribe request", "err", err)
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}
	success := h.pushService.Unsubscribe(req.Endpoint)
	if !success {
		http.Error(w, "Subscription not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusOK)
}
