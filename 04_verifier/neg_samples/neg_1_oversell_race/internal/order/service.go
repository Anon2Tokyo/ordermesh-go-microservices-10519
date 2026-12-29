package order

import (
	"context"
	"encoding/json"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"ordermesh/internal/model"
	"ordermesh/internal/rpc"
	"ordermesh/internal/store"
)

type Service struct {
	store     *store.OrderStore
	inv       *rpc.Client
	idemMu    sync.Mutex
	idemLocks map[string]*sync.Mutex
}

func NewService(s *store.OrderStore, inventoryURL string) *Service {
	return &Service{
		store:     s,
		inv:       rpc.NewClient(inventoryURL),
		idemLocks: make(map[string]*sync.Mutex),
	}
}

func (s *Service) lockIdem(key string) func() {
	if key == "" {
		return func() {}
	}
	s.idemMu.Lock()
	mu, ok := s.idemLocks[key]
	if !ok {
		mu = &sync.Mutex{}
		s.idemLocks[key] = mu
	}
	s.idemMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/debug/goroutines", s.handleGoroutines)
	mux.HandleFunc("/v1/orders", s.handleOrders)
	mux.HandleFunc("/v1/orders/", s.handleGetOrder)
	mux.HandleFunc("/v1/outbox", s.handleListOutbox)
	mux.HandleFunc("/v1/outbox/claim", s.handleClaimOutbox)
	mux.HandleFunc("/v1/outbox/ack", s.handleAckOutbox)
	mux.HandleFunc("/v1/outbox/nack", s.handleNackOutbox)
	mux.HandleFunc("/v1/admin/reset", s.handleReset)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "order-svc"})
}

func (s *Service) handleGoroutines(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"goroutines": runtime.NumGoroutine()})
}

func (s *Service) handleReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, model.APIError{Code: "method_not_allowed", Message: "POST required"})
		return
	}
	s.idemMu.Lock()
	s.idemLocks = make(map[string]*sync.Mutex)
	s.idemMu.Unlock()
	if err := s.store.Reset(); err != nil {
		writeJSON(w, http.StatusInternalServerError, model.APIError{Code: "internal_error", Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Service) handleOrders(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, model.APIError{Code: "method_not_allowed", Message: "POST required"})
		return
	}
	var req model.CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIError{Code: "bad_json", Message: err.Error()})
		return
	}
	if strings.TrimSpace(req.CustomerID) == "" || len(req.Items) == 0 {
		writeJSON(w, http.StatusBadRequest, model.APIError{Code: "invalid_request", Message: "customer_id and items required"})
		return
	}
	// Serialize concurrent calls sharing the same idempotency_key to prevent cross-request Saga release.
	unlock := s.lockIdem(req.IdempotencyKey)
	defer unlock()

	if existing, ok := s.store.GetByIdem(req.IdempotencyKey); ok {
		writeJSON(w, http.StatusOK, existing)
		return
	}

	ctx := r.Context()
	var cancel context.CancelFunc
	if dl, ok := rpc.ParseDeadlineFromRequest(r); ok {
		ctx, cancel = context.WithDeadline(ctx, dl)
		defer cancel()
	}

	orderID := s.store.NextID("ord")
	reserveReq := model.ReserveRequest{
		OrderID:        orderID,
		IdempotencyKey: req.IdempotencyKey,
		Items:          req.Items,
	}
	var reserveResp struct {
		Reservation model.Reservation `json:"reservation"`
		TotalCents  int64             `json:"total_cents"`
	}
	status, raw, err := s.inv.PostJSON(ctx, "/v1/inventory/reserve", reserveReq, &reserveResp, nil)
	if err != nil {
		if rpc.IsTimeoutErr(err) || ctx.Err() != nil {
			writeJSON(w, http.StatusGatewayTimeout, model.APIError{Code: "deadline_exceeded", Message: err.Error()})
		} else {
			writeJSON(w, http.StatusBadGateway, model.APIError{Code: "bad_gateway", Message: err.Error()})
		}
		return
	}
	if status != http.StatusCreated {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(raw)
		return
	}

	if req.SimulatePostReserveFail {
		compCtx, compCancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _, _ = s.inv.PostJSON(compCtx, "/v1/inventory/release", model.ReleaseRequest{
			ReservationID:  reserveResp.Reservation.ReservationID,
			IdempotencyKey: "comp-" + orderID,
		}, nil, nil)
		compCancel()
		now := time.Now().UTC()
		o := model.Order{
			OrderID:        orderID,
			IdempotencyKey: req.IdempotencyKey,
			CustomerID:     req.CustomerID,
			Items:          req.Items,
			ReservationID:  reserveResp.Reservation.ReservationID,
			Status:         model.OrderCancelled,
			TotalCents:     reserveResp.TotalCents,
			FailureReason:  "simulated_post_reserve_failure",
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		saved, err := s.store.SaveOrderWithOutbox(o, nil)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, model.APIError{Code: "internal_error", Message: err.Error()})
			return
		}
		writeJSON(w, http.StatusConflict, saved)
		return
	}

	now := time.Now().UTC()
	o := model.Order{
		OrderID:        orderID,
		IdempotencyKey: req.IdempotencyKey,
		CustomerID:     req.CustomerID,
		Items:          req.Items,
		ReservationID:  reserveResp.Reservation.ReservationID,
		Status:         model.OrderConfirmed,
		TotalCents:     reserveResp.TotalCents,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	evt := &model.OutboxEvent{
		EventID:     s.store.NextID("evt"),
		AggregateID: orderID,
		EventType:   "order.confirmed",
		Payload: map[string]any{
			"order_id":    orderID,
			"customer_id": req.CustomerID,
			"total_cents": reserveResp.TotalCents,
		},
		Status:    model.OutboxPending,
		CreatedAt: now,
	}
	saved, err := s.store.SaveOrderWithOutbox(o, evt)
	if err != nil {
		compCtx, compCancel := context.WithTimeout(context.Background(), 3*time.Second)
		_, _, _ = s.inv.PostJSON(compCtx, "/v1/inventory/release", model.ReleaseRequest{
			ReservationID:  reserveResp.Reservation.ReservationID,
			IdempotencyKey: "comp-persist-" + orderID,
		}, nil, nil)
		compCancel()
		writeJSON(w, http.StatusInternalServerError, model.APIError{Code: "internal_error", Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *Service) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/v1/orders/")
	o, err := s.store.GetOrder(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, model.APIError{Code: "not_found", Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Service) handleListOutbox(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	writeJSON(w, http.StatusOK, map[string]any{"events": s.store.ListOutbox(status)})
}

func (s *Service) handleClaimOutbox(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkerID string `json:"worker_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if strings.TrimSpace(body.WorkerID) == "" {
		body.WorkerID = "relay-worker"
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": s.store.ClaimPendingOutbox(body.WorkerID)})
}

func (s *Service) handleAckOutbox(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EventID string `json:"event_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.EventID == "" {
		writeJSON(w, http.StatusBadRequest, model.APIError{Code: "invalid_request", Message: "event_id required"})
		return
	}
	if err := s.store.MarkOutboxSent(body.EventID); err != nil {
		writeJSON(w, http.StatusNotFound, model.APIError{Code: "not_found", Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Service) handleNackOutbox(w http.ResponseWriter, r *http.Request) {
	var body struct {
		EventID string `json:"event_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.EventID == "" {
		writeJSON(w, http.StatusBadRequest, model.APIError{Code: "invalid_request", Message: "event_id required"})
		return
	}
	if err := s.store.ReleaseOutboxClaim(body.EventID); err != nil {
		writeJSON(w, http.StatusNotFound, model.APIError{Code: "not_found", Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
