package ordermesh_test

import (
	"context"
	"testing"

	"ordermesh/internal/model"
	"ordermesh/internal/store"
)

func TestSmokeSingleOrderReserve(t *testing.T) {
	s, err := store.NewInventoryStore("")
	if err != nil {
		t.Fatalf("init store: %v", err)
	}
	res, total, err := s.Reserve(context.Background(), model.ReserveRequest{
		OrderID:        "ord-smoke-1",
		IdempotencyKey: "idem-smoke-1",
		Items:          []model.LineItem{{SKUID: "SKU-A", Qty: 2}},
	})
	if err != nil {
		t.Fatalf("reserve failed: %v", err)
	}
	if res.Status != model.ReservationReserved {
		t.Fatalf("unexpected status: %s", res.Status)
	}
	if total != 25800 {
		t.Fatalf("expected 25800 cents, got %d", total)
	}
	sku, _ := s.GetSKU("SKU-A")
	if sku.Available != 98 || sku.Reserved != 2 {
		t.Fatalf("unexpected stock: %+v", sku)
	}
}
