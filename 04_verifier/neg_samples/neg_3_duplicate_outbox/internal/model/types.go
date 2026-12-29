package model

import "time"

type SKU struct {
	SKUID     string `json:"sku_id"`
	Name      string `json:"name"`
	Total     int    `json:"total"`
	Available int    `json:"available"`
	Reserved  int    `json:"reserved"`
	UnitCents int64  `json:"unit_cents"`
	DelayMs   int    `json:"delay_ms,omitempty"`
}

type LineItem struct {
	SKUID string `json:"sku_id"`
	Qty   int    `json:"qty"`
}

type ReservationStatus string

const (
	ReservationReserved  ReservationStatus = "RESERVED"
	ReservationCommitted ReservationStatus = "COMMITTED"
	ReservationReleased  ReservationStatus = "RELEASED"
)

type Reservation struct {
	ReservationID  string            `json:"reservation_id"`
	OrderID        string            `json:"order_id"`
	IdempotencyKey string            `json:"idempotency_key"`
	Items          []LineItem        `json:"items"`
	Status         ReservationStatus `json:"status"`
	ReleaseKey     string            `json:"release_key,omitempty"`
	CreatedAt      time.Time         `json:"created_at"`
	UpdatedAt      time.Time         `json:"updated_at"`
}

type ReserveRequest struct {
	OrderID        string     `json:"order_id"`
	IdempotencyKey string     `json:"idempotency_key"`
	Items          []LineItem `json:"items"`
	SimulateFail   bool       `json:"simulate_fail,omitempty"`
}

type ReleaseRequest struct {
	ReservationID  string `json:"reservation_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

type OrderStatus string

const (
	OrderPending   OrderStatus = "PENDING"
	OrderConfirmed OrderStatus = "CONFIRMED"
	OrderCancelled OrderStatus = "CANCELLED"
	OrderFailed    OrderStatus = "FAILED"
)

type Order struct {
	OrderID        string      `json:"order_id"`
	IdempotencyKey string      `json:"idempotency_key"`
	CustomerID     string      `json:"customer_id"`
	Items          []LineItem  `json:"items"`
	ReservationID  string      `json:"reservation_id,omitempty"`
	Status         OrderStatus `json:"status"`
	TotalCents     int64       `json:"total_cents"`
	FailureReason  string      `json:"failure_reason,omitempty"`
	CreatedAt      time.Time   `json:"created_at"`
	UpdatedAt      time.Time   `json:"updated_at"`
}

type CreateOrderRequest struct {
	CustomerID              string     `json:"customer_id"`
	IdempotencyKey          string     `json:"idempotency_key"`
	Items                   []LineItem `json:"items"`
	SimulatePostReserveFail bool       `json:"simulate_post_reserve_fail,omitempty"`
}

type OutboxStatus string

const (
	OutboxPending  OutboxStatus = "PENDING"
	OutboxInFlight OutboxStatus = "IN_FLIGHT"
	OutboxSent     OutboxStatus = "SENT"
)

type OutboxEvent struct {
	EventID     string       `json:"event_id"`
	AggregateID string       `json:"aggregate_id"`
	EventType   string       `json:"event_type"`
	Payload     any          `json:"payload"`
	Status      OutboxStatus `json:"status"`
	Attempts    int          `json:"attempts"`
	ClaimedBy   string       `json:"claimed_by,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
	SentAt      *time.Time   `json:"sent_at,omitempty"`
}

type APIError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
