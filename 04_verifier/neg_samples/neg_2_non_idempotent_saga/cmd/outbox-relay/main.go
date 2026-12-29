package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"ordermesh/internal/outbox"
)

func main() {
	addr := flag.String("addr", ":8083", "listen address")
	orderURL := flag.String("order", "http://127.0.0.1:8082", "order service URL")
	sinkURL := flag.String("sink", "http://127.0.0.1:8084/events", "notification sink URL")
	flag.Parse()

	rl := outbox.NewRelay(*orderURL, *sinkURL)
	srv := &http.Server{Addr: *addr, Handler: rl.Handler()}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("outbox-relay listening on %s", *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("outbox-relay failed: %v", err)
	}
}
