package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"strings"

	"ordermesh/internal/model"
	"ordermesh/internal/rpc"
	"ordermesh/internal/store"
)

type Service struct {
	store *store.InventoryStore
}

func NewService(s *store.InventoryStore) *Service {
	return &Service{store: s}
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/debug/goroutines", s.handleGoroutines)
	mux.HandleFunc("/v1/skus", s.handleListSKUs)
	mux.HandleFunc("/v1/inventory/reserve", s.handleReserve)
	mux.HandleFunc("/v1/inventory/release", s.handleRelease)
	mux.HandleFunc("/v1/inventory/reservations/", s.handleGetReservation)
	mux.HandleFunc("/v1/admin/reset", s.handleReset)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Service) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "inventory-svc"})
}

func (s *Service) handleGoroutines(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"goroutines": runtime.NumGoroutine()})
}

func (s *Service) handleListSKUs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"skus": s.store.ListSKUs()})
}

func (s *Service) handleGetReservation(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/v1/inventory/reservations/")
	res, err := s.store.GetReservation(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, model.APIError{Code: "not_found", Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Service) handleReset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, model.APIError{Code: "method_not_allowed", Message: "POST required"})
		return
	}
	var body struct {
		SKUs []*model.SKU `json:"skus"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	if err := s.store.Reset(body.SKUs); err != nil {
		if errors.Is(err, store.ErrInvalidRequest) {
			writeJSON(w, http.StatusBadRequest, model.APIError{Code: "invalid_request", Message: err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, model.APIError{Code: "reset_failed", Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Service) handleReserve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, model.APIError{Code: "method_not_allowed", Message: "POST required"})
		return
	}
	var req model.ReserveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIError{Code: "bad_json", Message: err.Error()})
		return
	}
	ctx := r.Context()
	if dl, ok := rpc.ParseDeadlineFromRequest(r); ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, dl)
		defer cancel()
	}

	// Context-aware direct call with buffered fallback: zero leaked goroutines on cancellation (D2).
	type resResult struct {
		res   model.Reservation
		total int64
		err   error
	}
	ch := make(chan resResult, 1)
	go func() {
		res, total, err := s.store.Reserve(ctx, req)
		ch <- resResult{res: res, total: total, err: err}
	}()

	select {
	case out := <-ch:
		if out.err != nil {
			switch {
			case errors.Is(out.err, context.DeadlineExceeded), errors.Is(out.err, context.Canceled):
				writeJSON(w, http.StatusGatewayTimeout, model.APIError{Code: "deadline_exceeded", Message: out.err.Error()})
			case errors.Is(out.err, store.ErrInvalidRequest):
				writeJSON(w, http.StatusBadRequest, model.APIError{Code: "invalid_request", Message: out.err.Error()})
			case errors.Is(out.err, store.ErrSKUNotFound):
				writeJSON(w, http.StatusNotFound, model.APIError{Code: "sku_not_found", Message: out.err.Error()})
			case errors.Is(out.err, store.ErrInsufficientStock):
				writeJSON(w, http.StatusConflict, model.APIError{Code: "insufficient_stock", Message: out.err.Error()})
			case errors.Is(out.err, store.ErrDeadlockDetected):
				writeJSON(w, http.StatusServiceUnavailable, model.APIError{Code: "deadlock_detected", Message: out.err.Error()})
			default:
				writeJSON(w, http.StatusInternalServerError, model.APIError{Code: "internal_error", Message: out.err.Error()})
			}
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"reservation": out.res,
			"total_cents": out.total,
		})
	case <-ctx.Done():
		writeJSON(w, http.StatusGatewayTimeout, model.APIError{Code: "deadline_exceeded", Message: ctx.Err().Error()})
	}
}

func (s *Service) handleRelease(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, model.APIError{Code: "method_not_allowed", Message: "POST required"})
		return
	}
	var req model.ReleaseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, model.APIError{Code: "bad_json", Message: err.Error()})
		return
	}
	if strings.TrimSpace(req.ReservationID) == "" {
		writeJSON(w, http.StatusBadRequest, model.APIError{Code: "invalid_request", Message: "reservation_id required"})
		return
	}
	res, err := s.store.Release(req)
	if err != nil {
		if errors.Is(err, store.ErrReservationNotFound) {
			writeJSON(w, http.StatusNotFound, model.APIError{Code: "not_found", Message: err.Error()})
			return
		}
		writeJSON(w, http.StatusInternalServerError, model.APIError{Code: "internal_error", Message: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reservation": res})
}
