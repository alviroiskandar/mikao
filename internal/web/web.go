// Package web is mikao's HTTP server.
package web

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/redis/go-redis/v9"

	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// shutdownTimeout is how long running requests may take to finish once
// the server was told to stop.
const shutdownTimeout = 10 * time.Second

// contentSecurityPolicy allows scripts from mikao's own files only. No
// script is written into a document, so none needs a nonce or a hash:
// the browser never runs the page data, whose type is JSON. Media in notes
// load from the servers that have them, which can be any with HTTPS, and
// plainHosts for development.
func contentSecurityPolicy(plainHosts []string) string {
	media := "https:"
	for _, host := range plainHosts {
		media += " http://" + host
	}
	return "default-src 'none'; " +
		"script-src 'self'; style-src 'self'; font-src 'self'; " +
		"connect-src 'self'; " +
		"img-src 'self' " + media + "; media-src " + media + "; " +
		"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"
}

// Options is what Handler needs.
type Options struct {
	// Origin is the public scheme and host, for canonical URLs. They are
	// left out if it is empty. Requests from it are never taken for
	// ones from another site.
	Origin string
	// Service runs the operations.
	Service *service.Service
	// Redis counts failed logins, or is nil to count only in memory.
	Redis *redis.Client
	// TrustedProxies may say in X-Forwarded-For where a request came
	// from.
	TrustedProxies []netip.Prefix
	// RendererURL is where the renderer listens. If it is empty, browsers
	// render every page.
	RendererURL string
	// PlainMediaHosts may serve pictures and videos over plain HTTP, as
	// host:port. They are the Misskey servers for development.
	PlainMediaHosts []string
	// Assets holds the files built for the browser, or is nil.
	Assets fs.FS
	Log    *slog.Logger
	// StreamPing is how often it is checked whether the browser at the
	// other end of a stream is there. It has a default.
	StreamPing time.Duration
}

// Handler returns the handler of all of mikao's URLs.
func Handler(o Options) (http.Handler, error) {
	built, err := loadAssets(o.Assets)
	if err != nil {
		return nil, err
	}
	if o.Assets == nil {
		o.Log.Warn("built without the files for the browser, pages have no script or style")
	}
	checkOrigin, err := sameOrigin(o.Origin, o.Log)
	if err != nil {
		return nil, err
	}
	auth := &auth{o.Service, &addresses{proxies: o.TrustedProxies, log: o.Log}}
	api := &api{auth, o.Log}
	p := &pages{auth: auth, origin: o.Origin, assets: built, log: o.Log}
	if o.RendererURL != "" {
		p.renderer = newRenderer(o.RendererURL, o.Log)
	}

	r := chi.NewRouter()
	r.Use(middleware.GetHead, securityHeaders(contentSecurityPolicy(o.PlainMediaHosts)), checkOrigin)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	for _, path := range built.paths {
		r.Get(path, built.serve)
	}
	// An older page may ask for a file that is gone; a script needs no
	// document for an answer.
	r.Get("/assets/*", missing)
	r.HandleFunc("/api/*", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, o.Log, errNotFound)
	})

	start := func(r *http.Request, login service.Login) (page, error) {
		open, err := o.Service.NewConnectionsOpen(r.Context(), login.Actor())
		return page{data: pagedata.Start{Open: open}}, err
	}
	// In advanced mode, "/" leads to the columns.
	p.handle(r, "/accounts", start)
	p.handlePublic(r, "/", func(r *http.Request, login *service.Login) (page, error) {
		if login != nil {
			if isAdvanced(r) {
				return page{}, &redirectError{columnsPath}
			}
			return start(r, *login)
		}
		return page{data: pagedata.Front{}, canonical: "/"}, nil
	})
	account := &account{auth, newThrottle(o.Redis, o.Log), o.Origin}
	account.register(r, p, api)
	(&settings{o.Service}).register(r, p, api)
	(&columns{o.Service}).register(r, p, api)
	(&admin{auth}).register(r, p, api)
	accounts := &accounts{o.Service, p, api}
	(&notes{o.Service}).register(r, accounts)
	(&users{o.Service}).register(r, accounts)
	(&notifications{o.Service}).register(r, api, accounts)
	(&noteWrites{o.Service}).register(r, accounts)
	(&scheduled{o.Service}).register(r, accounts)
	(&crossposts{o.Service, o.Log}).register(r, api)
	(&streams{auth, accounts, o.Log, cmp.Or(o.StreamPing, streamPing)}).register(r)
	(&connections{o.Service, o.Origin, o.Log}).register(r, p, api, accounts)
	(&adminConnections{o.Service, o.Log}).register(r, p, api)
	p.handlePublic(r, "/*", func(*http.Request, *service.Login) (page, error) {
		return page{}, errNotFound
	})
	return r, nil
}

func missing(w http.ResponseWriter, r *http.Request) {
	private(w)
	http.NotFound(w, r)
}

func securityHeaders(policy string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", policy)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "same-origin")
			next.ServeHTTP(w, r)
		})
	}
}

// Serve answers requests on ln until ctx is done, then lets the running
// ones finish. It closes ln.
func Serve(ctx context.Context, ln net.Listener, h http.Handler, log *slog.Logger) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()
	log.Info("listening", "address", ln.Addr().String())

	select {
	case err := <-failed:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	log.Info("shutting down")
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(stop); err != nil {
		return errors.Join(fmt.Errorf("shut down: %w", err), srv.Close())
	}
	return nil
}
