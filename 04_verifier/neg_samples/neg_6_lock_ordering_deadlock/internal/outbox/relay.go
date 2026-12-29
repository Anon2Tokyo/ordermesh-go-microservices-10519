package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"ordermesh/internal/model"
	"ordermesh/internal/rpc"
)

type Relay struct {
	orderClient *rpc.Client
	sinkURL     string
	httpClient  *http.Client
}

func NewRelay(orderURL, sinkURL string) *Relay {
	return &Relay{
		orderClient: rpc.NewClient(orderURL),
		sinkURL:     sinkURL,
		httpClient:  &http.Client{Timeout: 5 * time.Second},
	}
}

func (rl *Relay) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "outbox-relay"})
	})
	mux.HandleFunc("/v1/relay/run", rl.handleRunOnce)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (rl *Relay) handleRunOnce(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Workers int    `json:"workers"`
		SinkURL string `json:"sink_url"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	workers := body.Workers
	if workers <= 0 {
		workers = 1
	}
	sink := strings.TrimSpace(body.SinkURL)
	if sink == "" {
		sink = rl.sinkURL
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	totalSent := 0
	for i := 0; i < workers; i++ {
		wg.Add(1)
		workerID := fmt.Sprintf("relay-w-%d-%d", i, time.Now().UnixNano())
		go func(id string) {
			defer wg.Done()
			n := rl.dispatchOnce(r.Context(), id, sink)
			mu.Lock()
			totalSent += n
			mu.Unlock()
		}(workerID)
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, map[string]any{"dispatched": totalSent})
}

func (rl *Relay) dispatchOnce(ctx context.Context, workerID, sink string) int {
	var claimed struct {
		Events []model.OutboxEvent `json:"events"`
	}
	status, _, err := rl.orderClient.PostJSON(ctx, "/v1/outbox/claim", map[string]any{"worker_id": workerID}, &claimed, nil)
	if err != nil || status != http.StatusOK {
		return 0
	}
	dispatched := 0
	sinkClient := &rpc.Client{BaseURL: strings.TrimRight(sink, "/"), HTTP: rl.httpClient}
	for _, evt := range claimed.Events {
		headers := map[string]string{
			rpc.HeaderIdempotencyKey: evt.EventID,
		}
		st, _, err := sinkClient.PostJSON(ctx, "", evt, nil, headers)
		ctrlCtx, ctrlCancel := context.WithTimeout(context.Background(), 2*time.Second)
		if err == nil && st >= 200 && st < 300 {
			_, _, _ = rl.orderClient.PostJSON(ctrlCtx, "/v1/outbox/ack", map[string]any{"event_id": evt.EventID}, nil, nil)
			dispatched++
		} else {
			_, _, _ = rl.orderClient.PostJSON(ctrlCtx, "/v1/outbox/nack", map[string]any{"event_id": evt.EventID}, nil, nil)
		}
		ctrlCancel()
	}
	return dispatched
}
