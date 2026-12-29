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

type actorResp struct {
	res        model.Reservation
	totalCents int64
	err        error
}

type actorCmd struct {
	ctx   context.Context
	apply func() actorResp
	done  chan actorResp
}

// InventoryStore (Solution B) serializes all inventory mutations through a single-writer
// actor goroutine. Each command carries its own buffered result channel to prevent data races
// when callers time out or cancel mid-flight.
type InventoryStore struct {
	path      string
	skus      map[string]*model.SKU
	res       map[string]*model.Reservation
	byIdem    map[string]string
	seq       int64
	cmds      chan actorCmd
	closeOnce sync.Once
	closed    chan struct{}
	mu        sync.RWMutex
}

func NewInventoryStore(path string) (*InventoryStore, error) {
	s := &InventoryStore{
		path:   path,
		skus:   make(map[string]*model.SKU),
		res:    make(map[string]*model.Reservation),
		byIdem: make(map[string]string),
		cmds:   make(chan actorCmd, 256),
		closed: make(chan struct{}),
	}
	if path != "" {
		if err := s.load(); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	if len(s.skus) == 0 {
		s.seedDefaultsLocked()
	}
	go s.runActor()
	return s, nil
}

func (s *InventoryStore) Close() {
	s.closeOnce.Do(func() {
		close(s.closed)
	})
}

func (s *InventoryStore) runActor() {
	for {
		select {
		case <-s.closed:
			for {
				select {
				case cmd := <-s.cmds:
					cmd.done <- actorResp{err: errors.New("store_closed")}
				default:
					return
				}
			}
		case cmd := <-s.cmds:
			if cmd.ctx != nil && cmd.ctx.Err() != nil {
				cmd.done <- actorResp{err: cmd.ctx.Err()}
				continue
			}
			cmd.done <- cmd.apply()
		}
	}
}

func (s *InventoryStore) exec(ctx context.Context, fn func() actorResp) actorResp {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return actorResp{err: err}
	}
	done := make(chan actorResp, 1)
	select {
	case <-s.closed:
		return actorResp{err: errors.New("store_closed")}
	case s.cmds <- actorCmd{ctx: ctx, apply: fn, done: done}:
	case <-ctx.Done():
		return actorResp{err: ctx.Err()}
	}
	select {
	case resp := <-done:
		return resp
	case <-s.closed:
		return actorResp{err: errors.New("store_closed")}
	case <-ctx.Done():
		return actorResp{err: ctx.Err()}
	}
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

func (s *InventoryStore) Reset(skus []*model.SKU) error {
	r := s.exec(context.Background(), func() actorResp {
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, item := range skus {
			if item == nil || item.SKUID == "" {
				return actorResp{err: ErrInvalidRequest}
			}
		}
		prevSkus, prevRes, prevIdem := s.skus, s.res, s.byIdem
		s.skus = make(map[string]*model.SKU)
		s.res = make(map[string]*model.Reservation)
		s.byIdem = make(map[string]string)
		if len(skus) == 0 {
			s.seedDefaultsLocked()
		} else {
			for _, item := range skus {
				cp := *item
				s.skus[cp.SKUID] = &cp
			}
		}
		if err := s.persist(); err != nil {
			s.skus, s.res, s.byIdem = prevSkus, prevRes, prevIdem
			return actorResp{err: err}
		}
		return actorResp{}
	})
	return r.err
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

	maxDelay := 0
	s.mu.RLock()
	for _, id := range keys {
		if sku, ok := s.skus[id]; ok && sku.DelayMs > maxDelay {
			maxDelay = sku.DelayMs
		}
	}
	s.mu.RUnlock()
	if maxDelay > 0 {
		t := time.NewTimer(time.Duration(maxDelay) * time.Millisecond)
		select {
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return model.Reservation{}, 0, ctx.Err()
		}
	}

	r := s.exec(ctx, func() actorResp {
		if err := ctx.Err(); err != nil {
			return actorResp{err: err}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if req.IdempotencyKey != "" {
			if exID, ok := s.byIdem[req.IdempotencyKey]; ok {
				if ex, exists := s.res[exID]; exists {
					var tot int64
					for _, it := range ex.Items {
						if sk, ok2 := s.skus[it.SKUID]; ok2 {
							tot += sk.UnitCents * int64(it.Qty)
						}
					}
					cp := *ex
					cp.Items = append([]model.LineItem(nil), ex.Items...)
					return actorResp{res: cp, totalCents: tot}
				}
			}
		}
		var tot int64
		for _, id := range keys {
			sku, ok := s.skus[id]
			if !ok {
				return actorResp{err: ErrSKUNotFound}
			}
			if sku.Available < agg[id] {
				return actorResp{err: ErrInsufficientStock}
			}
			qty64 := int64(agg[id])
			if sku.UnitCents < 0 || (sku.UnitCents > 0 && qty64 > math.MaxInt64/sku.UnitCents) {
				return actorResp{err: ErrInvalidRequest}
			}
			line := sku.UnitCents * qty64
			if line > math.MaxInt64-tot {
				return actorResp{err: ErrInvalidRequest}
			}
			tot += line
		}
		for _, id := range keys {
			s.skus[id].Available -= agg[id]
			s.skus[id].Reserved += agg[id]
		}
		s.seq++
		id := fmt.Sprintf("res-%d-%d", time.Now().UnixNano(), s.seq)
		now := time.Now().UTC()
		items := make([]model.LineItem, 0, len(keys))
		for _, k := range keys {
			items = append(items, model.LineItem{SKUID: k, Qty: agg[k]})
		}
		res := &model.Reservation{
			ReservationID:  id,
			OrderID:        req.OrderID,
			IdempotencyKey: req.IdempotencyKey,
			Items:          items,
			Status:         model.ReservationReserved,
			CreatedAt:      now,
			UpdatedAt:      now,
		}
		s.res[id] = res
		if req.IdempotencyKey != "" {
			s.byIdem[req.IdempotencyKey] = id
		}
		if err := s.persist(); err != nil {
			delete(s.res, id)
			if req.IdempotencyKey != "" {
				delete(s.byIdem, req.IdempotencyKey)
			}
			for _, k := range keys {
				s.skus[k].Available += agg[k]
				s.skus[k].Reserved -= agg[k]
			}
			s.seq--
			return actorResp{err: err}
		}
		cp := *res
		cp.Items = append([]model.LineItem(nil), res.Items...)
		return actorResp{res: cp, totalCents: tot}
	})
	return r.res, r.totalCents, r.err
}

func (s *InventoryStore) Release(req model.ReleaseRequest) (model.Reservation, error) {
	r := s.exec(context.Background(), func() actorResp {
		s.mu.Lock()
		defer s.mu.Unlock()
		ex, ok := s.res[req.ReservationID]
		if !ok {
			return actorResp{err: ErrReservationNotFound}
		}
		if ex.Status == model.ReservationReleased {
			cp := *ex
			cp.Items = append([]model.LineItem(nil), ex.Items...)
			return actorResp{res: cp}
		}
		type skuSnap struct {
			avail int
			res   int
		}
		snaps := make(map[string]skuSnap, len(ex.Items))
		for _, it := range ex.Items {
			if sk, ok2 := s.skus[it.SKUID]; ok2 {
				if _, seen := snaps[it.SKUID]; !seen {
					snaps[it.SKUID] = skuSnap{avail: sk.Available, res: sk.Reserved}
				}
				sk.Available += it.Qty
				sk.Reserved -= it.Qty
				if sk.Reserved < 0 {
					sk.Reserved = 0
				}
				if sk.Available > sk.Total {
					sk.Available = sk.Total
				}
			}
		}
		prevStatus, prevKey, prevUpdated := ex.Status, ex.ReleaseKey, ex.UpdatedAt
		ex.Status = model.ReservationReleased
		ex.ReleaseKey = req.IdempotencyKey
		ex.UpdatedAt = time.Now().UTC()
		if err := s.persist(); err != nil {
			ex.Status, ex.ReleaseKey, ex.UpdatedAt = prevStatus, prevKey, prevUpdated
			for id, sn := range snaps {
				s.skus[id].Available = sn.avail
				s.skus[id].Reserved = sn.res
			}
			return actorResp{err: err}
		}
		cp := *ex
		cp.Items = append([]model.LineItem(nil), ex.Items...)
		return actorResp{res: cp}
	})
	return r.res, r.err
}
