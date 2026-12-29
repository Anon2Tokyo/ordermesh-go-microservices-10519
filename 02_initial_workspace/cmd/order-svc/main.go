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

	"ordermesh/internal/order"
	"ordermesh/internal/store"
)

func main() {
	addr := flag.String("addr", ":8082", "listen address")
	invURL := flag.String("inventory", "http://127.0.0.1:8081", "inventory service URL")
	dataPath := flag.String("data", "", "optional snapshot path")
	flag.Parse()

	s, err := store.NewOrderStore(*dataPath)
	if err != nil {
		log.Fatalf("init order store: %v", err)
	}
	svc := order.NewService(s, *invURL)
	srv := &http.Server{Addr: *addr, Handler: svc.Handler()}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("order-svc listening on %s", *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("order-svc failed: %v", err)
	}
}
