package mastodontest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Approve opens the URL at which an application asks for approval, signs in
// as a user and approves. It returns the URL to which the instance then
// sends the browser, without opening it.
func (in *Instance) Approve(ctx context.Context, username, authorizeURL string) (*url.URL, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	var back *url.URL
	browser := &http.Client{Jar: jar, CheckRedirect: func(req *http.Request, _ []*http.Request) error {
		if !strings.HasPrefix(req.URL.String(), in.URL+"/") || strings.HasPrefix(req.URL.Path, "/oauth/authorize/native") {
			back = req.URL
			return http.ErrUseLastResponse
		}
		return nil
	}}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, authorizeURL, nil)
	if err != nil {
		return nil, err
	}
	// The page for signing in, the one for approving, and one in between
	// if something was wrong.
	for range 3 {
		page, at, err := open(browser, req)
		if err != nil {
			return nil, err
		}
		if back != nil {
			return back, nil
		}
		action, fields := findForm(page)
		if fields == nil {
			return nil, fmt.Errorf("%s has nothing to approve: %s", at.Path, textOf(page))
		}
		if fields.Has("user[password]") {
			fields.Set("user[email]", username+"@example.com")
			fields.Set("user[password]", in.password)
		}
		target, err := at.Parse(action)
		if err != nil {
			return nil, err
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, target.String(), strings.NewReader(fields.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	return nil, errors.New("the instance asks again and again")
}

func open(browser *http.Client, req *http.Request) (page *html.Node, at *url.URL, err error) {
	res, err := browser.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	page, err = html.Parse(io.LimitReader(res.Body, 1<<20))
	return page, res.Request.URL, err
}

// findForm returns the form with which one signs in or approves. The other
// ones on these pages choose a language, or deny.
func findForm(page *html.Node) (action string, fields url.Values) {
	for n := range page.Descendants() {
		if n.DataAtom != atom.Form {
			continue
		}
		found := url.Values{}
		for in := range n.Descendants() {
			if in.DataAtom == atom.Input {
				found.Set(attribute(in, "name"), attribute(in, "value"))
			}
		}
		signsIn := found.Has("user[password]") && !found.Has("user[current_password]")
		if signsIn || found.Has("client_id") && found.Get("_method") == "" {
			return attribute(n, "action"), found
		}
	}
	return "", nil
}

func attribute(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}
	return ""
}

func textOf(page *html.Node) string {
	var words []string
	for n := range page.Descendants() {
		if n.Type == html.TextNode && n.Parent.DataAtom != atom.Script && n.Parent.DataAtom != atom.Style {
			words = append(words, strings.Fields(n.Data)...)
		}
	}
	return strings.Join(words, " ")
}
