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

	"ordermesh/internal/inventory"
	"ordermesh/internal/store"
)

func main() {
	addr := flag.String("addr", ":8081", "listen address")
	dataPath := flag.String("data", "", "optional snapshot path")
	flag.Parse()

	s, err := store.NewInventoryStore(*dataPath)
	if err != nil {
		log.Fatalf("init inventory store: %v", err)
	}
	svc := inventory.NewService(s)
	srv := &http.Server{Addr: *addr, Handler: svc.Handler()}

	go func() {
		sigCh := make(chan os.Signal, 1)
		signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
		<-sigCh
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	log.Printf("inventory-svc listening on %s", *addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("inventory-svc failed: %v", err)
	}
}
