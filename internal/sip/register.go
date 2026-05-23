package sip

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/emiago/sipgo"
	gosip "github.com/emiago/sipgo/sip"

	"github.com/starnix/call_weather/internal/config"
)

// Registrar manages SIP REGISTER and periodic re-registration.
type Registrar struct {
	cfg        config.SIPConfig
	client     *sipgo.Client
	localIP    string
	localPort  int
	registered atomic.Bool

	cseq   uint32
	callID string
	tag    string
}

func newRegistrar(cfg config.SIPConfig, client *sipgo.Client, localIP string) *Registrar {
	return &Registrar{
		cfg:       cfg,
		client:    client,
		localIP:   localIP,
		localPort: cfg.LocalPort,
		callID:    newCallID(localIP),
		tag:       newTag(),
	}
}

// IsRegistered reports whether the last registration attempt succeeded.
func (r *Registrar) IsRegistered() bool { return r.registered.Load() }

// Run registers immediately then re-registers at the configured interval.
// On failure it retries every 10 s so the registration never goes stale.
// Blocks until ctx is cancelled, then sends a de-REGISTER.
func (r *Registrar) Run(ctx context.Context) {
	interval := r.cfg.RegisterInterval.D()
	refresh := time.Duration(float64(interval) * 0.8)

	for ctx.Err() == nil {
		if err := r.register(ctx, int(interval.Seconds())); err != nil {
			slog.Error("registration failed", "err", err)
			r.registered.Store(false)
			select {
			case <-time.After(10 * time.Second):
			case <-ctx.Done():
			}
			continue
		}
		select {
		case <-time.After(refresh):
		case <-ctx.Done():
		}
	}

	dCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := r.register(dCtx, 0); err != nil {
		slog.Warn("de-registration failed", "err", err)
	}
}

func (r *Registrar) register(ctx context.Context, expires int) error {
	r.cseq++

	req := r.buildREGISTER(expires, r.cseq, "", "")
	resp, err := r.sendRequest(ctx, req)
	if err != nil {
		return err
	}

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == 407 {
		authHdrName := "Authorization"
		challHdrName := "WWW-Authenticate"
		if resp.StatusCode == 407 {
			authHdrName = "Proxy-Authorization"
			challHdrName = "Proxy-Authenticate"
		}

		challHdr := resp.GetHeader(challHdrName)
		if challHdr == nil {
			if challHdrName == "WWW-Authenticate" {
				challHdr = resp.GetHeader("Proxy-Authenticate")
			} else {
				challHdr = resp.GetHeader("WWW-Authenticate")
			}
		}
		if challHdr == nil {
			return fmt.Errorf("registration: got %d but no auth challenge header", resp.StatusCode)
		}

		dp := ParseDigestChallenge(challHdr.Value())
		sipURI := fmt.Sprintf("sip:%s:%d", r.cfg.Domain, r.cfg.Port)
		authVal := BuildAuthorization(dp, r.cfg.AuthID, r.cfg.Password, "REGISTER", sipURI, "", "")

		r.cseq++
		req2 := r.buildREGISTER(expires, r.cseq, authHdrName, authVal)
		resp, err = r.sendRequest(ctx, req2)
		if err != nil {
			return err
		}
	}

	if resp.StatusCode == 200 {
		if expires > 0 {
			r.registered.Store(true)
			slog.Info("SIP registered", "server", r.cfg.Server, "user", r.cfg.Username, "expires", expires)
		} else {
			r.registered.Store(false)
			slog.Info("SIP de-registered")
		}
		return nil
	}

	r.registered.Store(false)
	return fmt.Errorf("registration: unexpected status %d %s", resp.StatusCode, resp.Reason)
}

func (r *Registrar) buildREGISTER(expires int, cseq uint32, authHdrName string, authVal string) *gosip.Request {
	reqURI := gosip.Uri{Host: r.cfg.Domain, Port: r.cfg.Port}
	req := gosip.NewRequest(gosip.REGISTER, reqURI)

	from := &gosip.FromHeader{
		DisplayName: r.cfg.DisplayName,
		Address:     gosip.Uri{User: r.cfg.Username, Host: r.cfg.Domain},
		Params:      gosip.NewParams(),
	}
	from.Params.Add("tag", r.tag)
	req.AppendHeader(from)

	req.AppendHeader(&gosip.ToHeader{
		Address: gosip.Uri{User: r.cfg.Username, Host: r.cfg.Domain},
	})

	callID := gosip.CallIDHeader(r.callID)
	req.AppendHeader(&callID)

	req.AppendHeader(&gosip.CSeqHeader{SeqNo: cseq, MethodName: gosip.REGISTER})

	req.AppendHeader(&gosip.ContactHeader{
		Address: gosip.Uri{User: r.cfg.Username, Host: r.localIP, Port: r.localPort},
	})

	req.AppendHeader(gosip.NewHeader("Expires", strconv.Itoa(expires)))
	req.AppendHeader(gosip.NewHeader("Max-Forwards", "70"))
	req.AppendHeader(gosip.NewHeader("Content-Length", "0"))

	if authVal != "" {
		req.AppendHeader(gosip.NewHeader(authHdrName, authVal))
	}

	req.SetDestination(fmt.Sprintf("%s:%d", r.cfg.Server, r.cfg.Port))

	return req
}

func (r *Registrar) sendRequest(ctx context.Context, req *gosip.Request) (*gosip.Response, error) {
	tx, err := r.client.TransactionRequest(ctx, req, sipgo.ClientRequestBuild)
	if err != nil {
		return nil, fmt.Errorf("REGISTER transaction: %w", err)
	}
	defer tx.Terminate()

	select {
	case resp := <-tx.Responses():
		return resp, nil
	case <-tx.Done():
		return nil, fmt.Errorf("REGISTER transaction ended without response")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
