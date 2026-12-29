package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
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
	for _, item := range skus {
		if item == nil || item.SKUID == "" {
			return ErrInvalidRequest
		}
	}
	prevSkus, prevRes, prevIdem, prevLocks := s.skus, s.res, s.byIdem, s.skuLocks
	s.skus = make(map[string]*model.SKU)
	s.res = make(map[string]*model.Reservation)
	s.byIdem = make(map[string]string)
	s.skuLocks = make(map[string]*sync.Mutex)
	if len(skus) == 0 {
		s.seedDefaultsLocked()
	} else {
		for _, item := range skus {
			cp := *item
			s.skus[cp.SKUID] = &cp
			s.skuLocks[cp.SKUID] = &sync.Mutex{}
		}
	}
	if err := s.persist(); err != nil {
		s.skus, s.res, s.byIdem, s.skuLocks = prevSkus, prevRes, prevIdem, prevLocks
		return err
	}
	return nil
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

func (s *InventoryStore) Reserve(ctx context.Context, req model.ReserveRequest) (model.Reservation, int64, error) {
	if len(req.Items) == 0 {
		return model.Reservation{}, 0, ErrInvalidRequest
	}
	// Aggregate duplicate SKUs and sort IDs canonically to eliminate AB-BA deadlocks (D5).
	agg := make(map[string]int, len(req.Items))
	for _, it := range req.Items {
		if it.SKUID == "" || it.Qty <= 0 {
			return model.Reservation{}, 0, ErrInvalidRequest
		}
		if it.Qty > math.MaxInt-agg[it.SKUID] {
			return model.Reservation{}, 0, ErrInvalidRequest
		}
		agg[it.SKUID] += it.Qty
	}
	keys := make([]string, 0, len(agg))
	for k := range agg {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	// Honour simulated delay respecting context cancellation BEFORE holding locks (D2 & D4).
	maxDelay := 0
	s.mu.RLock()
	for _, id := range keys {
		if sku, ok := s.skus[id]; ok && sku.DelayMs > maxDelay {
			maxDelay = sku.DelayMs
		}
	}
	s.mu.RUnlock()
	if maxDelay > 0 {
		timer := time.NewTimer(time.Duration(maxDelay) * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return model.Reservation{}, 0, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return model.Reservation{}, 0, err
	}

	acquired := make([]*sync.Mutex, 0, len(keys))
	for _, id := range keys {
		mu := s.getSKULock(id)
		mu.Lock()
		acquired = append(acquired, mu)
	}
	defer func() {
		for j := len(acquired) - 1; j >= 0; j-- {
			acquired[j].Unlock()
		}
	}()

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return model.Reservation{}, 0, err
	}
	if req.IdempotencyKey != "" {
		if existingID, ok := s.byIdem[req.IdempotencyKey]; ok {
			if existing, exists := s.res[existingID]; exists {
				var tot int64
				for _, it := range existing.Items {
					if sku, ok2 := s.skus[it.SKUID]; ok2 {
						tot += sku.UnitCents * int64(it.Qty)
					}
				}
				cp := *existing
				cp.Items = append([]model.LineItem(nil), existing.Items...)
				return cp, tot, nil
			}
		}
	}

	var totalCents int64
	for _, id := range keys {
		sku, ok := s.skus[id]
		if !ok {
			return model.Reservation{}, 0, ErrSKUNotFound
		}
		qty := agg[id]
		if sku.Available < qty {
			return model.Reservation{}, 0, ErrInsufficientStock
		}
		qty64 := int64(qty)
		if sku.UnitCents < 0 || (sku.UnitCents > 0 && qty64 > math.MaxInt64/sku.UnitCents) {
			return model.Reservation{}, 0, ErrInvalidRequest
		}
		line := sku.UnitCents * qty64
		if line > math.MaxInt64-totalCents {
			return model.Reservation{}, 0, ErrInvalidRequest
		}
		totalCents += line
	}
	for _, id := range keys {
		qty := agg[id]
		s.skus[id].Available -= qty
		s.skus[id].Reserved += qty
	}
	s.seq++
	id := fmt.Sprintf("res-%d-%d", time.Now().UnixNano(), s.seq)
	now := time.Now().UTC()
	normItems := make([]model.LineItem, 0, len(keys))
	for _, k := range keys {
		normItems = append(normItems, model.LineItem{SKUID: k, Qty: agg[k]})
	}
	r := &model.Reservation{
		ReservationID:  id,
		OrderID:        req.OrderID,
		IdempotencyKey: req.IdempotencyKey,
		Items:          normItems,
		Status:         model.ReservationReserved,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	s.res[id] = r
	if req.IdempotencyKey != "" {
		s.byIdem[req.IdempotencyKey] = id
	}
	if err := s.persist(); err != nil {
		delete(s.res, id)
		if req.IdempotencyKey != "" {
			delete(s.byIdem, req.IdempotencyKey)
		}
		for _, k := range keys {
			qty := agg[k]
			s.skus[k].Available += qty
			s.skus[k].Reserved -= qty
		}
		s.seq--
		return model.Reservation{}, 0, err
	}
	cp := *r
	cp.Items = append([]model.LineItem(nil), r.Items...)
	return cp, totalCents, nil
}

func (s *InventoryStore) Release(req model.ReleaseRequest) (model.Reservation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.res[req.ReservationID]
	if !ok {
		return model.Reservation{}, ErrReservationNotFound
	}
	// Idempotent Saga compensation guard (D3): return existing RELEASED state without double-refund.
	if r.Status == model.ReservationReleased {
		cp := *r
		cp.Items = append([]model.LineItem(nil), r.Items...)
		return cp, nil
	}
	type skuSnap struct {
		avail int
		res   int
	}
	snaps := make(map[string]skuSnap, len(r.Items))
	for _, it := range r.Items {
		if sku, exists := s.skus[it.SKUID]; exists {
			if _, seen := snaps[it.SKUID]; !seen {
				snaps[it.SKUID] = skuSnap{avail: sku.Available, res: sku.Reserved}
			}
			sku.Available += it.Qty
			sku.Reserved -= it.Qty
			if sku.Reserved < 0 {
				sku.Reserved = 0
			}
			if sku.Available > sku.Total {
				sku.Available = sku.Total
			}
		}
	}
	prevStatus, prevKey, prevUpdated := r.Status, r.ReleaseKey, r.UpdatedAt
	r.Status = model.ReservationReleased
	r.ReleaseKey = req.IdempotencyKey
	r.UpdatedAt = time.Now().UTC()
	if err := s.persist(); err != nil {
		r.Status, r.ReleaseKey, r.UpdatedAt = prevStatus, prevKey, prevUpdated
		for id, sn := range snaps {
			s.skus[id].Available = sn.avail
			s.skus[id].Reserved = sn.res
		}
		return model.Reservation{}, err
	}
	cp := *r
	cp.Items = append([]model.LineItem(nil), r.Items...)
	return cp, nil
}
