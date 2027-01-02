package proxy

import (
	"context"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/agentic-software-engineers/o3s/internal/config"
	"github.com/agentic-software-engineers/o3s/internal/refusal"
)

// httpsHandler serves the requests the cage sends over TLS: it swaps the secret into every request inside the tunnel
// and sends it on to the host over TLS the proxy checks.
type httpsHandler struct{}

// Protocol names HTTPS.
func (httpsHandler) Protocol() string { return config.HTTPS }

// Refuse answers with the proxy's HTTP answer, naming the verdict.
func (httpsHandler) Refuse(c net.Conn, e *refusal.Error) {
	refusal.Answer(c, refusal.HTTP, e)
}

// Serve ends the cage's TLS and serves every request inside until the cage is done with the connection, and carries a
// tunnel that opens with anything but TLS untouched. A client that hangs up right after the handshake, asking for
// nothing, has its source noted, as that is how a client that checks the certificate after the handshake turns it
// down.
func (httpsHandler) Serve(ctx context.Context, t *Tunnel) error {
	// Carry a tunnel the cage opens with anything but TLS untouched, as the secret rides in HTTPS alone
	if intercept, err := t.CarryAllButTLS(ctx); !intercept {
		return err
	}
	// Stop when the cage's TLS fails to end at the proxy
	if err := t.StartTLS(ctx, "h2", "http/1.1"); err != nil {
		return err
	}
	p, host, source := t.p, t.to.host, t.to.source
	shaken := time.Now()
	var asked atomic.Bool
	inject, closeIdle := p.injector(t.to)
	defer closeIdle()
	done := make(chan struct{})
	var once sync.Once
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked.Store(true)
			inject.ServeHTTP(w, r)
		}),
		ReadHeaderTimeout: headerTimeout,
		BaseContext:       func(net.Listener) context.Context { return ctx },
		ErrorLog:          p.srv.ErrorLog,
		ConnState: func(_ net.Conn, st http.ConnState) {
			// Tell the tunnel once the server is done with the cage's connection
			if st == http.StateClosed {
				once.Do(func() { close(done) })
			}
			// Tell the tunnel once a switch of protocols, which takes the connection over, closes it
			if st == http.StateHijacked {
				go func() {
					<-t.own.closed
					once.Do(func() { close(done) })
				}()
			}
		},
	}
	l := &single{c: t.conn, done: make(chan struct{})}
	go func() { _ = srv.Serve(l) }()
	stop := context.AfterFunc(ctx, func() { _ = srv.Close() })
	defer stop()
	<-done
	_ = l.Close()
	// Hand the source's later tunnels to the host itself where its client hung up right after the handshake
	if source != "" && !asked.Load() && time.Since(shaken) < hangUpWindow {
		p.declined.add(source, host)
		p.log.Info("tunnel", "host", host, "source", source, "reason", "the client hung up after the handshake")
	}
	return nil
}
