package store

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ordermesh/internal/model"
)

func TestInventoryResetRejectsNilSKU(t *testing.T) {
	tmp := t.TempDir()
	s, err := NewInventoryStore(filepath.Join(tmp, "inventory.json"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	err = s.Reset([]*model.SKU{nil})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest on nil SKU, got %v", err)
	}
}

func TestInventoryReserveRejectsTotalCentsOverflow(t *testing.T) {
	tmp := t.TempDir()
	s, err := NewInventoryStore(filepath.Join(tmp, "inventory.json"))
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	if err := s.Reset([]*model.SKU{{
		SKUID:     "SKU-BIG",
		Name:      "Overflow Check",
		Total:     10,
		Available: 10,
		Reserved:  0,
		UnitCents: math.MaxInt64 / 2,
	}}); err != nil {
		t.Fatalf("reset: %v", err)
	}
	_, _, err = s.Reserve(context.Background(), model.ReserveRequest{
		OrderID:        "ord-big",
		IdempotencyKey: "idem-big",
		Items:          []model.LineItem{{SKUID: "SKU-BIG", Qty: 3}},
	})
	if !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest on int64 overflow, got %v", err)
	}
}

func TestInventoryPersistFailureRollsBackMemory(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "inventory.json")
	s, err := NewInventoryStore(p)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	r1, _, err := s.Reserve(context.Background(), model.ReserveRequest{
		OrderID:        "ord-1",
		IdempotencyKey: "idem-1",
		Items:          []model.LineItem{{SKUID: "SKU-A", Qty: 1}},
	})
	if err != nil {
		t.Fatalf("initial reserve: %v", err)
	}
	// Block atomic rename target temp file with a directory to force persist() error.
	if err := os.Mkdir(p+".tmp", 0o755); err != nil {
		t.Fatalf("mkdir tmp blocker: %v", err)
	}
	_, _, err = s.Reserve(context.Background(), model.ReserveRequest{
		OrderID:        "ord-2",
		IdempotencyKey: "idem-2",
		Items:          []model.LineItem{{SKUID: "SKU-A", Qty: 2}},
	})
	if err == nil {
		t.Fatalf("expected persist error on Reserve")
	}
	for _, sk := range s.ListSKUs() {
		if sk.SKUID == "SKU-A" && (sk.Available != 99 || sk.Reserved != 1) {
			t.Fatalf("Reserve rollback failed: got avail=%d reserved=%d", sk.Available, sk.Reserved)
		}
	}
	_, err = s.Release(model.ReleaseRequest{ReservationID: r1.ReservationID, IdempotencyKey: "rel-1"})
	if err == nil {
		t.Fatalf("expected persist error on Release")
	}
	got, err := s.GetReservation(r1.ReservationID)
	if err != nil || got.Status != model.ReservationReserved {
		t.Fatalf("Release rollback failed: status=%v err=%v", got.Status, err)
	}
}

func TestOrderStorePersistFailurePropagatesAndRollsBack(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "orders.json")
	s, err := NewOrderStore(p)
	if err != nil {
		t.Fatalf("new order store: %v", err)
	}
	if err := os.Mkdir(p+".tmp", 0o755); err != nil {
		t.Fatalf("mkdir tmp blocker: %v", err)
	}
	now := time.Now().UTC()
	_, err = s.SaveOrderWithOutbox(model.Order{
		OrderID:        "ord-fail",
		IdempotencyKey: "idem-fail",
		CustomerID:     "c1",
		Status:         model.OrderConfirmed,
		CreatedAt:      now,
		UpdatedAt:      now,
	}, &model.OutboxEvent{
		EventID:     "evt-fail",
		AggregateID: "ord-fail",
		Status:      model.OutboxPending,
		CreatedAt:   now,
	})
	if err == nil {
		t.Fatalf("expected persist error from SaveOrderWithOutbox")
	}
	if _, gerr := s.GetOrder("ord-fail"); !errors.Is(gerr, ErrOrderNotFound) {
		t.Fatalf("expected rolled-back order not found, got %v", gerr)
	}
	if len(s.ListOutbox("")) != 0 {
		t.Fatalf("expected rolled-back outbox empty")
	}
}

func TestInventoryResetPreservesStateOnInvalidOrPersistFailure(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "inventory.json")
	s, err := NewInventoryStore(p)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	before := len(s.ListSKUs())
	if err := s.Reset([]*model.SKU{nil}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("expected ErrInvalidRequest, got %v", err)
	}
	if got := len(s.ListSKUs()); got != before {
		t.Fatalf("Reset(nil) wiped memory: got %d SKUs, want %d", got, before)
	}
	if err := os.Mkdir(p+".tmp", 0o755); err != nil {
		t.Fatalf("mkdir tmp blocker: %v", err)
	}
	if err := s.Reset([]*model.SKU{{SKUID: "SKU-NEW", Total: 1, Available: 1}}); err == nil {
		t.Fatalf("expected persist error on Reset")
	}
	if got := len(s.ListSKUs()); got != before {
		t.Fatalf("Reset persist failure did not rollback: got %d SKUs, want %d", got, before)
	}
}

func TestOrderStoreResetRollsBackOnPersistFailure(t *testing.T) {
	tmp := t.TempDir()
	p := filepath.Join(tmp, "orders.json")
	s, err := NewOrderStore(p)
	if err != nil {
		t.Fatalf("new order store: %v", err)
	}
	now := time.Now().UTC()
	if _, err := s.SaveOrderWithOutbox(model.Order{
		OrderID: "ord-keep", IdempotencyKey: "idem-keep", CustomerID: "c1", Status: model.OrderConfirmed, CreatedAt: now, UpdatedAt: now,
	}, nil); err != nil {
		t.Fatalf("save order: %v", err)
	}
	if err := os.Mkdir(p+".tmp", 0o755); err != nil {
		t.Fatalf("mkdir tmp blocker: %v", err)
	}
	if err := s.Reset(); err == nil {
		t.Fatalf("expected persist error on OrderStore.Reset")
	}
	if _, err := s.GetOrder("ord-keep"); err != nil {
		t.Fatalf("OrderStore.Reset did not rollback: %v", err)
	}
}
