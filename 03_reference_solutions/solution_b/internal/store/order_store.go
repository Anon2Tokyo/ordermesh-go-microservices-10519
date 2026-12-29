package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ordermesh/internal/model"
)

var (
	ErrOrderNotFound = errors.New("order_not_found")
)

type OrderSnapshot struct {
	Orders map[string]*model.Order       `json:"orders"`
	ByIdem map[string]string             `json:"by_idem"`
	Outbox map[string]*model.OutboxEvent `json:"outbox"`
}

type OrderStore struct {
	mu     sync.RWMutex
	path   string
	orders map[string]*model.Order
	byIdem map[string]string
	outbox map[string]*model.OutboxEvent
	seq    int64
}

func NewOrderStore(path string) (*OrderStore, error) {
	s := &OrderStore{
		path:   path,
		orders: make(map[string]*model.Order),
		byIdem: make(map[string]string),
		outbox: make(map[string]*model.OutboxEvent),
	}
	if path != "" {
		if err := s.load(); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	return s, nil
}

func (s *OrderStore) load() error {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	var snap OrderSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return err
	}
	if snap.Orders != nil {
		s.orders = snap.Orders
	}
	if snap.ByIdem != nil {
		s.byIdem = snap.ByIdem
	}
	if snap.Outbox != nil {
		s.outbox = snap.Outbox
	}
	return nil
}

func (s *OrderStore) persist() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	snap := OrderSnapshot{
		Orders: s.orders,
		ByIdem: s.byIdem,
		Outbox: s.outbox,
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *OrderStore) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prevOrders, prevIdem, prevOutbox := s.orders, s.byIdem, s.outbox
	s.orders = make(map[string]*model.Order)
	s.byIdem = make(map[string]string)
	s.outbox = make(map[string]*model.OutboxEvent)
	if err := s.persist(); err != nil {
		s.orders, s.byIdem, s.outbox = prevOrders, prevIdem, prevOutbox
		return err
	}
	return nil
}

func (s *OrderStore) NextID(prefix string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	return fmt.Sprintf("%s-%d-%d", prefix, time.Now().UnixNano(), s.seq)
}

func (s *OrderStore) SaveOrderWithOutbox(o model.Order, evt *model.OutboxEvent) (model.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o.IdempotencyKey != "" {
		if existingID, ok := s.byIdem[o.IdempotencyKey]; ok {
			if existing, exists := s.orders[existingID]; exists {
				cp := *existing
				cp.Items = append([]model.LineItem(nil), existing.Items...)
				return cp, nil
			}
		}
	}
	cp := o
	cp.Items = append([]model.LineItem(nil), o.Items...)
	s.orders[cp.OrderID] = &cp
	if cp.IdempotencyKey != "" {
		s.byIdem[cp.IdempotencyKey] = cp.OrderID
	}
	if evt != nil {
		ecp := *evt
		s.outbox[ecp.EventID] = &ecp
	}
	if err := s.persist(); err != nil {
		delete(s.orders, cp.OrderID)
		if cp.IdempotencyKey != "" {
			delete(s.byIdem, cp.IdempotencyKey)
		}
		if evt != nil {
			delete(s.outbox, evt.EventID)
		}
		return model.Order{}, err
	}
	return cp, nil
}

func (s *OrderStore) GetOrder(id string) (model.Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	o, ok := s.orders[id]
	if !ok {
		return model.Order{}, ErrOrderNotFound
	}
	cp := *o
	cp.Items = append([]model.LineItem(nil), o.Items...)
	return cp, nil
}

func (s *OrderStore) GetByIdem(key string) (model.Order, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if key == "" {
		return model.Order{}, false
	}
	id, ok := s.byIdem[key]
	if !ok {
		return model.Order{}, false
	}
	o, ok := s.orders[id]
	if !ok {
		return model.Order{}, false
	}
	cp := *o
	cp.Items = append([]model.LineItem(nil), o.Items...)
	return cp, true
}

func (s *OrderStore) ListOutbox(statusFilter string) []model.OutboxEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.OutboxEvent, 0, len(s.outbox))
	for _, e := range s.outbox {
		if statusFilter == "" || string(e.Status) == statusFilter {
			out = append(out, *e)
		}
	}
	return out
}

// ClaimPendingOutbox atomically transitions PENDING events to IN_FLIGHT for the caller worker.
func (s *OrderStore) ClaimPendingOutbox(workerID string) []model.OutboxEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.OutboxEvent, 0)
	for _, e := range s.outbox {
		if e.Status == model.OutboxPending {
			e.Status = model.OutboxInFlight
			e.ClaimedBy = workerID
			e.Attempts++
			out = append(out, *e)
		}
	}
	if len(out) > 0 {
		if err := s.persist(); err != nil {
			for _, ev := range out {
				if cur, ok := s.outbox[ev.EventID]; ok {
					cur.Status = model.OutboxPending
					cur.ClaimedBy = ""
					if cur.Attempts > 0 {
						cur.Attempts--
					}
				}
			}
			return nil
		}
	}
	return out
}

func (s *OrderStore) ListPendingOutbox() []model.OutboxEvent {
	return s.ClaimPendingOutbox("default-worker")
}

func (s *OrderStore) MarkOutboxSent(eventID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.outbox[eventID]
	if !ok {
		return errors.New("outbox_event_not_found")
	}
	if e.Status == model.OutboxSent {
		return nil
	}
	prevStatus, prevSentAt := e.Status, e.SentAt
	now := time.Now().UTC()
	e.Status = model.OutboxSent
	e.SentAt = &now
	if err := s.persist(); err != nil {
		e.Status, e.SentAt = prevStatus, prevSentAt
		return err
	}
	return nil
}

func (s *OrderStore) ReleaseOutboxClaim(eventID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.outbox[eventID]
	if !ok {
		return errors.New("outbox_event_not_found")
	}
	if e.Status == model.OutboxInFlight {
		prevBy := e.ClaimedBy
		e.Status = model.OutboxPending
		e.ClaimedBy = ""
		if err := s.persist(); err != nil {
			e.Status = model.OutboxInFlight
			e.ClaimedBy = prevBy
			return err
		}
	}
	return nil
}
