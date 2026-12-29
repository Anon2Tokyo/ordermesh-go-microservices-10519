package main

import (
	"context"
	"flag"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"ordermesh/internal/rpc"
)

func proxy(targetBase string) http.HandlerFunc {
	client := &http.Client{}
	base := strings.TrimRight(targetBase, "/")
	return func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		var cancel context.CancelFunc
		if dl, ok := rpc.ParseDeadlineFromRequest(r); ok {
			ctx, cancel = context.WithDeadline(ctx, dl)
		} else {
			ctx, cancel = context.WithTimeout(ctx, rpc.DefaultTimeout)
		}
		defer cancel()

		req, err := http.NewRequestWithContext(ctx, r.Method, base+r.URL.RequestURI(), r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if ct := r.Header.Get("Content-Type"); ct != "" {
			req.Header.Set("Content-Type", ct)
		}
		if dl, ok := ctx.Deadline(); ok {
			req.Header.Set(rpc.HeaderDeadlineUnixNano, strconv.FormatInt(dl.UnixNano(), 10))
		}
		if gt := r.Header.Get(rpc.HeaderGrpcTimeout); gt != "" {
			req.Header.Set(rpc.HeaderGrpcTimeout, gt)
		}
		if ik := r.Header.Get(rpc.HeaderIdempotencyKey); ik != "" {
			req.Header.Set(rpc.HeaderIdempotencyKey, ik)
		}
		resp, err := client.Do(req)
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			if rpc.IsTimeoutErr(err) || ctx.Err() != nil {
				w.WriteHeader(http.StatusGatewayTimeout)
				_, _ = w.Write([]byte(`{"code":"deadline_exceeded","message":"downstream timeout"}`))
			} else {
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte(`{"code":"bad_gateway","message":"downstream transport error"}`))
			}
			return
		}
		defer resp.Body.Close()
		if ct := resp.Header.Get("Content-Type"); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	}
}

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	invURL := flag.String("inventory", "http://127.0.0.1:8081", "inventory service URL")
	orderURL := flag.String("order", "http://127.0.0.1:8082", "order service URL")
	relayURL := flag.String("relay", "http://127.0.0.1:8083", "outbox relay URL")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok","service":"gateway"}`))
	})
	mux.HandleFunc("/v1/skus", proxy(*invURL))
	mux.HandleFunc("/v1/inventory/", proxy(*invURL))
	mux.HandleFunc("/v1/orders", proxy(*orderURL))
	mux.HandleFunc("/v1/orders/", proxy(*orderURL))
	mux.HandleFunc("/v1/outbox", proxy(*orderURL))
	mux.HandleFunc("/v1/outbox/", proxy(*orderURL))
	mux.HandleFunc("/v1/relay/", proxy(*relayURL))

	srv := &http.Server{Addr: *addr, Handler: mux}
	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("gateway listening on %s", *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("gateway failed: %v", err)
	}
}
