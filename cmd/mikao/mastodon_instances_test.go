//go:build mastodon

package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/service"
)

// An account is connected, and mikao killed when the server has made a post, but
// before it hears of that. Another mikao does not send it again. This is one
// test, as Mastodon lets few applications be registered.
func TestMastodonOnTheCommandLine(t *testing.T) {
	for _, in := range mastodontest.Instances(t) {
		t.Run(in.Name, func(t *testing.T) { killServer(t, in) })
	}
}

func killServer(t *testing.T, in *mastodontest.Instance) {
	target, err := url.Parse(in.URL)
	if err != nil {
		t.Fatal(err)
	}
	var held atomic.Bool
	made, release := make(chan struct{}), make(chan struct{})
	proxy := httptest.NewServer(&httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target); r.Out.Host = target.Host },
		ModifyResponse: func(r *http.Response) error {
			if r.Request.Method != http.MethodPost || r.Request.URL.Path != "/api/v1/statuses" || !held.CompareAndSwap(false, true) {
				return nil
			}
			body, err := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			close(made)
			<-release
			return err
		},
	})
	t.Cleanup(proxy.Close)

	c := newCLI(t)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", target.Host+","+strings.TrimPrefix(proxy.URL, "http://"))
	c.add("alice", authz.User)
	approve := func(page string) string {
		shown, err := in.Approve(t.Context(), "carol", page)
		if err != nil {
			t.Error(err)
			return "none"
		}
		return shown.Query().Get("code")
	}
	out, _ := approving(t, exitOK, approve, "account", "add", in.URL, "--owner", "alice", "--json")
	connected := decode[api.Connection](t, out)
	if connected.Username != "carol" || connected.State != service.StateActive {
		t.Errorf("got %+v", connected)
	}
	account := connected.ID
	for _, table := range []string{"connections", "oauth_apps"} {
		if _, err := c.pool.Exec(t.Context(), "UPDATE "+table+" SET origin = $1", proxy.URL); err != nil {
			t.Fatal(err)
		}
	}
	mark := "killed " + service.NewSubmissionKey()
	run := func(args ...string) api.ScheduledPost {
		t.Helper()
		out, _ := c.run(exitOK, "", append(append([]string{"schedule"}, args...), "--account", account, "--json")...)
		return decode[api.ScheduledPost](t, out)
	}
	plan := func(text string) api.ScheduledPost {
		return run("post", text, "--visibility", "home", "--at", time.Now().UTC().Format("2006-01-02T15:04Z"))
	}
	post := plan(mark + " once")
	first := startServe(t)
	select {
	case <-made:
	case <-time.After(20 * time.Second):
		t.Fatal("the post was not sent")
	}
	if err := first.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = first.Wait()
	close(release)
	if _, err := c.pool.Exec(t.Context(), "UPDATE scheduled_posts SET claimed_at = now() - interval '121 seconds'"); err != nil {
		t.Fatal(err)
	}
	marker := plan(mark + " marker")
	startServe(t)
	for end := time.Now().Add(20 * time.Second); run("show", marker.ID).State != service.ScheduledPosted; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the second server posts nothing")
		}
	}
	if got := run("show", post.ID); got.State != service.ScheduledUnknown || got.Post == nil {
		t.Errorf("with another server it is %+v", got)
	}
	var all []struct{ Content string }
	carol := in.Users[2]
	if err := in.Call(t.Context(), carol.Token, http.MethodGet, "/api/v1/accounts/"+carol.ID+"/statuses?limit=40", nil, &all); err != nil {
		t.Fatal(err)
	}
	times := map[string]int{}
	for _, p := range all {
		for _, text := range []string{"once", "marker"} {
			if strings.Contains(p.Content, mark+" "+text) {
				times[text]++
			}
		}
	}
	if times["once"] != 1 || times["marker"] != 1 {
		t.Errorf("the server has %v", times)
	}
	out, _ = c.run(exitOK, "", "account", "remove", account, "--yes", "--json")
	if !*decode[accountOutput](t, out).KeyRevoked {
		t.Errorf("got %s", out)
	}
}
