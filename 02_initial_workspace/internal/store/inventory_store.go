package store

import (
	"context"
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
	ErrSKUNotFound         = errors.New("sku_not_found")
	ErrInsufficientStock   = errors.New("insufficient_stock")
	ErrReservationNotFound = errors.New("reservation_not_found")
	ErrInvalidRequest      = errors.New("invalid_request")
	ErrDeadlockDetected    = errors.New("deadlock_detected")
)

type InventorySnapshot struct {
	SKUs         map[string]*model.SKU         `json:"skus"`
	Reservations map[string]*model.Reservation `json:"reservations"`
	ByIdemKey    map[string]string             `json:"by_idem_key"`
}

type InventoryStore struct {
	mu       sync.RWMutex
	path     string
	skus     map[string]*model.SKU
	res      map[string]*model.Reservation
	byIdem   map[string]string
	skuLocks map[string]*sync.Mutex
	seq      int64
}

func NewInventoryStore(path string) (*InventoryStore, error) {
	s := &InventoryStore{
		path:     path,
		skus:     make(map[string]*model.SKU),
		res:      make(map[string]*model.Reservation),
		byIdem:   make(map[string]string),
		skuLocks: make(map[string]*sync.Mutex),
	}
	if path != "" {
		if err := s.load(); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	if len(s.skus) == 0 {
		s.seedDefaults()
	}
	return s, nil
}

func (s *InventoryStore) seedDefaults() {
	defaults := []*model.SKU{
		{SKUID: "SKU-A", Name: "Mechanical Keyboard", Total: 100, Available: 100, Reserved: 0, UnitCents: 12900},
		{SKUID: "SKU-B", Name: "USB-C Dock Pro", Total: 100, Available: 100, Reserved: 0, UnitCents: 8900},
		{SKUID: "SKU-HOT", Name: "Limited Edition GPU", Total: 5, Available: 5, Reserved: 0, UnitCents: 99900},
		{SKUID: "SKU-SLOW", Name: "Warehouse Cold-Storage Item", Total: 50, Available: 50, Reserved: 0, UnitCents: 4900, DelayMs: 1200},
	}
	for _, sku := range defaults {
		s.skus[sku.SKUID] = sku
		s.skuLocks[sku.SKUID] = &sync.Mutex{}
	}
	_ = s.persist()
}

func (s *InventoryStore) load() error {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	var snap InventorySnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return err
	}
	if snap.SKUs != nil {
		s.skus = snap.SKUs
	}
	if snap.Reservations != nil {
		s.res = snap.Reservations
	}
	if snap.ByIdemKey != nil {
		s.byIdem = snap.ByIdemKey
	}
	for id := range s.skus {
		s.skuLocks[id] = &sync.Mutex{}
	}
	return nil
}

func (s *InventoryStore) persist() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	snap := InventorySnapshot{
		SKUs:         s.skus,
		Reservations: s.res,
		ByIdemKey:    s.byIdem,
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

func (s *InventoryStore) getSKULock(id string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	mu, ok := s.skuLocks[id]
	if !ok {
		mu = &sync.Mutex{}
		s.skuLocks[id] = mu
	}
	return mu
}

func (s *InventoryStore) Reset(skus []*model.SKU) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.skus = make(map[string]*model.SKU)
	s.res = make(map[string]*model.Reservation)
	s.byIdem = make(map[string]string)
	s.skuLocks = make(map[string]*sync.Mutex)
	if len(skus) == 0 {
		s.seedDefaultsLocked()
		return nil
	}
	for _, item := range skus {
		cp := *item
		s.skus[cp.SKUID] = &cp
		s.skuLocks[cp.SKUID] = &sync.Mutex{}
	}
	return s.persist()
}

func (s *InventoryStore) seedDefaultsLocked() {
	defaults := []*model.SKU{
		{SKUID: "SKU-A", Name: "Mechanical Keyboard", Total: 100, Available: 100, Reserved: 0, UnitCents: 12900},
		{SKUID: "SKU-B", Name: "USB-C Dock Pro", Total: 100, Available: 100, Reserved: 0, UnitCents: 8900},
		{SKUID: "SKU-HOT", Name: "Limited Edition GPU", Total: 5, Available: 5, Reserved: 0, UnitCents: 99900},
		{SKUID: "SKU-SLOW", Name: "Warehouse Cold-Storage Item", Total: 50, Available: 50, Reserved: 0, UnitCents: 4900, DelayMs: 1200},
	}
	for _, sku := range defaults {
		s.skus[sku.SKUID] = sku
		s.skuLocks[sku.SKUID] = &sync.Mutex{}
	}
	_ = s.persist()
}

func (s *InventoryStore) ListSKUs() []model.SKU {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]model.SKU, 0, len(s.skus))
	for _, v := range s.skus {
		out = append(out, *v)
	}
	return out
}

func (s *InventoryStore) GetSKU(id string) (model.SKU, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.skus[id]
	if !ok {
		return model.SKU{}, ErrSKUNotFound
	}
	return *v, nil
}

func (s *InventoryStore) GetReservation(id string) (model.Reservation, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.res[id]
	if !ok {
		return model.Reservation{}, ErrReservationNotFound
	}
	cp := *r
	cp.Items = append([]model.LineItem(nil), r.Items...)
	return cp, nil
}

func lockWithTimeout(mu *sync.Mutex, d time.Duration) bool {
	deadline := time.Now().Add(d)
	for {
		if mu.TryLock() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (s *InventoryStore) Reserve(ctx context.Context, req model.ReserveRequest) (model.Reservation, int64, error) {
	if len(req.Items) == 0 {
		return model.Reservation{}, 0, ErrInvalidRequest
	}
	for _, it := range req.Items {
		if it.SKUID == "" || it.Qty <= 0 {
			return model.Reservation{}, 0, ErrInvalidRequest
		}
	}

	// Fast path for single-SKU flash-sale reservations.
	if len(req.Items) == 1 {
		it := req.Items[0]
		s.mu.RLock()
		sku, ok := s.skus[it.SKUID]
		if !ok {
			s.mu.RUnlock()
			return model.Reservation{}, 0, ErrSKUNotFound
		}
		avail := sku.Available
		delayMs := sku.DelayMs
		unitCents := sku.UnitCents
		s.mu.RUnlock()

		if delayMs > 0 {
			select {
			case <-time.After(time.Duration(delayMs) * time.Millisecond):
			case <-ctx.Done():
				return model.Reservation{}, 0, ctx.Err()
			}
		}
		if avail < it.Qty {
			return model.Reservation{}, 0, ErrInsufficientStock
		}
		time.Sleep(35 * time.Millisecond)

		s.mu.Lock()
		s.seq++
		id := fmt.Sprintf("res-%d-%d", time.Now().UnixNano(), s.seq)
		s.skus[it.SKUID].Available = avail - it.Qty
		s.skus[it.SKUID].Reserved += it.Qty
		now := time.Now().UTC()
		r := &model.Reservation{
			ReservationID:  id,
			OrderID:        req.OrderID,
			IdempotencyKey: req.IdempotencyKey,
			Items:          append([]model.LineItem(nil), req.Items...),
			Status:         model.ReservationReserved,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		s.res[id] = r
		if req.IdempotencyKey != "" {
			s.byIdem[req.IdempotencyKey] = id
		}
		_ = s.persist()
		s.mu.Unlock()
		return *r, unitCents * int64(it.Qty), nil
	}

	// Acquire per-SKU mutexes for multi-SKU reservation.
	acquired := make([]*sync.Mutex, 0, len(req.Items))
	for i, it := range req.Items {
		mu := s.getSKULock(it.SKUID)
		if !lockWithTimeout(mu, 600*time.Millisecond) {
			for j := len(acquired) - 1; j >= 0; j-- {
				acquired[j].Unlock()
			}
			return model.Reservation{}, 0, ErrDeadlockDetected
		}
		acquired = append(acquired, mu)
		if len(req.Items) > 1 && i == 0 {
			time.Sleep(35 * time.Millisecond)
		}
	}
	defer func() {
		for j := len(acquired) - 1; j >= 0; j-- {
			acquired[j].Unlock()
		}
	}()

	s.mu.Lock()
	defer s.mu.Unlock()
	var totalCents int64
	for _, it := range req.Items {
		sku, ok := s.skus[it.SKUID]
		if !ok {
			return model.Reservation{}, 0, ErrSKUNotFound
		}
		if sku.Available < it.Qty {
			return model.Reservation{}, 0, ErrInsufficientStock
		}
		totalCents += sku.UnitCents * int64(it.Qty)
	}
	for _, it := range req.Items {
		s.skus[it.SKUID].Available -= it.Qty
		s.skus[it.SKUID].Reserved += it.Qty
	}
	s.seq++
	id := fmt.Sprintf("res-%d-%d", time.Now().UnixNano(), s.seq)
	now := time.Now().UTC()
	r := &model.Reservation{
		ReservationID:  id,
		OrderID:        req.OrderID,
		IdempotencyKey: req.IdempotencyKey,
		Items:          append([]model.LineItem(nil), req.Items...),
		Status:         model.ReservationReserved,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.res[id] = r
	if req.IdempotencyKey != "" {
		s.byIdem[req.IdempotencyKey] = id
	}
	_ = s.persist()
	return *r, totalCents, nil
}

// Release refunds a reservation back to available stock.
func (s *InventoryStore) Release(req model.ReleaseRequest) (model.Reservation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.res[req.ReservationID]
	if !ok {
		return model.Reservation{}, ErrReservationNotFound
	}
	// Restore reserved quantities to available stock.
	for _, it := range r.Items {
		if sku, exists := s.skus[it.SKUID]; exists {
			sku.Available += it.Qty
			sku.Reserved -= it.Qty
		}
	}
	r.Status = model.ReservationReleased
	r.ReleaseKey = req.IdempotencyKey
	r.UpdatedAt = time.Now().UTC()
	_ = s.persist()
	cp := *r
	cp.Items = append([]model.LineItem(nil), r.Items...)
	return cp, nil
}
