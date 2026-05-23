package sip

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/emiago/sipgo"
	gosip "github.com/emiago/sipgo/sip"

	"github.com/starnix/call_weather/internal/audio"
	"github.com/starnix/call_weather/internal/config"
	"github.com/starnix/call_weather/internal/weather"
)

var ipv4Resolver = &net.Resolver{
	PreferGo: true,
	Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "udp4", "8.8.8.8:53")
	},
}

// UA is the top-level SIP user agent.
type UA struct {
	cfg    config.Config
	engine *audio.Engine

	sipUA   *sipgo.UserAgent
	server  *sipgo.Server
	client  *sipgo.Client
	reg     *Registrar
	calls   *CallManager
	localIP string

	healthMu  sync.RWMutex
	healthy   bool
	healthSrv *http.Server
}

// New creates a UA but does not start it.
func New(cfg config.Config, engine *audio.Engine, weatherCli *weather.Client) (*UA, error) {
	localIP, err := localIPFor(cfg.SIP.Server)
	if err != nil {
		return nil, fmt.Errorf("detecting local IP: %w", err)
	}

	sipUA, err := sipgo.NewUA(
		sipgo.WithUserAgent("WeatherLine/1.0 (sipgo)"),
		sipgo.WithUserAgentHostname(localIP),
		sipgo.WithUserAgentDNSResolver(ipv4Resolver),
	)
	if err != nil {
		return nil, fmt.Errorf("sipgo UA: %w", err)
	}

	srv, err := sipgo.NewServer(sipUA,
		sipgo.WithServerLogger(slog.Default()),
	)
	if err != nil {
		return nil, fmt.Errorf("sipgo server: %w", err)
	}

	client, err := sipgo.NewClient(sipUA,
		sipgo.WithClientHostname(localIP),
		sipgo.WithClientNAT(),
	)
	if err != nil {
		return nil, fmt.Errorf("sipgo client: %w", err)
	}

	contact := gosip.ContactHeader{
		Address: gosip.Uri{
			User: cfg.SIP.Username,
			Host: localIP,
			Port: cfg.SIP.LocalPort,
		},
	}

	calls := newCallManager(cfg.SIP, engine, weatherCli, cfg.Callers, client, contact, localIP)

	ua := &UA{
		cfg:     cfg,
		engine:  engine,
		sipUA:   sipUA,
		server:  srv,
		client:  client,
		reg:     newRegistrar(cfg.SIP, client, localIP),
		calls:   calls,
		localIP: localIP,
	}

	srv.OnInvite(calls.HandleInvite)
	srv.OnAck(calls.HandleAck)
	srv.OnBye(calls.HandleBye)
	srv.OnOptions(calls.HandleOptions)

	return ua, nil
}

// Start begins listening, registers, and blocks until ctx is cancelled.
func (ua *UA) Start(ctx context.Context) error {
	listenAddr := fmt.Sprintf("0.0.0.0:%d", ua.cfg.SIP.LocalPort)
	slog.Info("SIP listening", "addr", listenAddr, "transport", ua.cfg.SIP.Transport)

	go func() {
		if err := ua.server.ListenAndServe(ctx, ua.cfg.SIP.Transport, listenAddr); err != nil {
			slog.Error("SIP listen error", "err", err)
		}
	}()

	select {
	case <-time.After(100 * time.Millisecond):
	case <-ctx.Done():
		return ctx.Err()
	}

	go ua.reg.Run(ctx)
	go ua.runHealthServer(ctx)

	<-ctx.Done()

	slog.Info("shutting down: terminating active calls")
	shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ua.calls.TerminateAll(shutCtx)

	return nil
}

func (ua *UA) IsRegistered() bool { return ua.reg.IsRegistered() }

func (ua *UA) runHealthServer(ctx context.Context) {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if ua.reg.IsRegistered() {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("ok\n")) //nolint:errcheck
		} else {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte("not registered\n")) //nolint:errcheck
		}
	})

	srv := &http.Server{Addr: "0.0.0.0:9090", Handler: mux}
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(shutCtx) //nolint:errcheck
	}()

	slog.Info("health endpoint listening", "addr", "0.0.0.0:9090")
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Warn("health server error", "err", err)
	}
}
