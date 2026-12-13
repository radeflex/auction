package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"auction/internal/app"
	"auction/internal/config"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	mode := flag.String("mode", "all", "api, worker, or all")
	flag.Parse()
	if *mode != "api" && *mode != "worker" && *mode != "all" {
		slog.Error("invalid mode")
		os.Exit(1)
	}
	c, err := config.Load()
	if err != nil {
		slog.Error("configuration failed", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	initCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	a, err := app.New(initCtx, c)
	cancel()
	if err != nil {
		slog.Error("startup failed", "error", err)
		os.Exit(1)
	}
	defer a.Close()
	if *mode != "worker" {
		initCtx, cancel = context.WithTimeout(ctx, 30*time.Second)
		err = a.Prepare(initCtx)
		cancel()
		if err != nil {
			slog.Error("initialization failed", "error", err)
			os.Exit(1)
		}
	}
	var wg sync.WaitGroup
	if *mode != "api" {
		wg.Add(1)
		go func() { defer wg.Done(); a.RunWorker(ctx) }()
	}
	if *mode == "worker" {
		<-ctx.Done()
		wg.Wait()
		return
	}
	server := &http.Server{Addr: c.Addr, Handler: a.Routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 1 << 20}
	go func() {
		slog.Info("HTTP server started", "address", c.Addr, "mode", *mode)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("HTTP server failed", "error", err)
			stop()
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err = server.Shutdown(shutdown); err != nil {
		slog.Error("graceful shutdown failed", "error", err)
	}
	wg.Wait()
}
