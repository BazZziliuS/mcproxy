package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/BazZziliuS/mcproxy"
	"github.com/BazZziliuS/mcproxy/internal/logger"
)

func main() {
	configPath := flag.String("config", "config.json", "path to configuration file")
	flag.Parse()

	if err := run(*configPath); err != nil {
		fmt.Fprintf(os.Stderr, "mcproxy: %v\n", err)
		os.Exit(1)
	}
}

func run(configPath string) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	app, err := mcproxy.New(configPath)
	if err != nil {
		return err
	}

	if err := app.Start(ctx); err != nil {
		return err
	}

	// SIGHUP triggers config reload.
	reload := make(chan os.Signal, 1)
	signal.Notify(reload, syscall.SIGHUP)

	for {
		select {
		case <-ctx.Done():
			app.Stop()
			logger.Info("shutdown complete")
			return nil
		case <-reload:
			if err := app.Reload(ctx); err != nil {
				logger.Error("reload failed", "err", err)
			}
		}
	}
}
