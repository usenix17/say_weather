package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/starnix/call_weather/internal/audio"
	"github.com/starnix/call_weather/internal/config"
	"github.com/starnix/call_weather/internal/sip"
	"github.com/starnix/call_weather/internal/weather"
)

func main() {
	cfgPath := flag.String("config", "configs/config.yaml", "path to config YAML")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	initLogger(cfg.Logging)

	if !audio.EspeakAvailable() {
		slog.Warn("espeak-ng not found in PATH — calls will connect but be silent until installed")
	}

	engine, err := audio.NewEngine()
	if err != nil {
		slog.Error("audio engine init failed", "err", err)
		os.Exit(1)
	}

	weatherCli := weather.NewClient(cfg.Weather.HTTPTimeout.D())

	ua, err := sip.New(*cfg, engine, weatherCli)
	if err != nil {
		slog.Error("SIP UA init failed", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	slog.Info("call_weather starting",
		"server", cfg.SIP.Server,
		"user", cfg.SIP.Username,
		"codec", cfg.Audio.Codec,
	)

	if err := ua.Start(ctx); err != nil && err != context.Canceled {
		slog.Error("UA exited with error", "err", err)
		os.Exit(1)
	}
	slog.Info("call_weather stopped")
}

func initLogger(cfg config.LoggingConfig) {
	var level slog.Level
	switch cfg.Level {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if cfg.Format == "text" {
		h = slog.NewTextHandler(os.Stdout, opts)
	} else {
		h = slog.NewJSONHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(h))
}
