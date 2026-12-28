package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"mikao/internal/breaker"
)

const (
	// renderTimeout limits what rendering may add to a request. After it
	// the browser renders the page.
	renderTimeout = 500 * time.Millisecond
	// maxRendered is the largest answer accepted from the renderer.
	maxRendered = 8 << 20
)

// rendered is the renderer's answer; web/src/renderer/render.tsx.
type rendered struct {
	HTML string `json:"html"`
	Head head   `json:"head"`
}

type head struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// renderer asks the Node process to turn views into HTML.
type renderer struct {
	url     string
	client  http.Client
	breaker breaker.Breaker
	log     *slog.Logger
}

func newRenderer(url string, log *slog.Logger) *renderer {
	return &renderer{
		url: url + "/render",
		log: log,
		client: http.Client{
			// Its own transport: no proxy from the environment, and idle
			// connections end before the renderer closes them.
			Transport: &http.Transport{
				MaxIdleConnsPerHost: 16,
				IdleConnTimeout:     30 * time.Second,
			},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
			Timeout: renderTimeout,
		},
	}
}

// errNoAnswer marks failures of the renderer itself. Others concern one
// page and say nothing about the next.
var errNoAnswer = errors.New("no answer")

// render returns the HTML of the page called name from its encoded view,
// or false if the browser has to render it.
func (r *renderer) render(ctx context.Context, name string, view []byte) (rendered, bool) {
	if ctx.Err() != nil || !r.breaker.Allow() {
		return rendered{}, false
	}
	// A client that disconnects doesn't end the request to the renderer,
	// which would look like a failure of the renderer. React could not
	// stop halfway anyway.
	out, err := r.ask(context.WithoutCancel(ctx), view)
	if errors.Is(err, errNoAnswer) {
		if r.breaker.Failed() {
			r.log.Warn("renderer is down, browsers render pages", "error", err)
		}
		return rendered{}, false
	}
	if r.breaker.Succeeded() {
		r.log.Info("renderer is back")
	}
	if err != nil {
		r.log.Warn("page not rendered", "page", name, "error", err)
		return rendered{}, false
	}
	return out, true
}

func (r *renderer) ask(ctx context.Context, view []byte) (rendered, error) {
	var out rendered
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.url, bytes.NewReader(view))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := r.client.Do(req)
	if err != nil {
		return out, fmt.Errorf("%w: %w", errNoAnswer, err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxRendered+1))
	switch {
	case err != nil:
		return out, fmt.Errorf("%w: %w", errNoAnswer, err)
	case res.StatusCode != http.StatusOK:
		return out, fmt.Errorf("renderer answered %s", res.Status)
	case len(body) > maxRendered:
		return out, fmt.Errorf("more than %d bytes", maxRendered)
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return out, fmt.Errorf("renderer's answer: %w", err)
	}
	if out.HTML == "" {
		return out, errors.New("renderer's answer has no html")
	}
	return out, nil
}
