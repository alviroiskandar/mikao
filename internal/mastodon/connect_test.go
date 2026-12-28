package mastodon

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

const (
	accountJSON = `{"id":"1","username":"alice","acct":"alice","display_name":"Alice","created_at":"2026-12-28T00:00:00.000Z",
		"note":"<p>hi</p>","moved":null,"hide_collections":null,"source":{"privacy":"unlisted","follow_requests_count":2}}`
	instanceJSON = `{"domain":"example.com","version":"5.0.4","api_versions":{"mastodon":12}}`
)

func TestTypes(t *testing.T) {
	client, _ := fakeServer(t, answers(200, accountJSON))
	me, err := client.Me(t.Context())
	if err != nil || me.ID != "1" || me.Domain() != "" || me.Source.Privacy != VisibilityUnlisted || me.Source.FollowRequestsCount != 2 ||
		me.CreatedAt.IsZero() || me.HideCollections {
		t.Errorf("got %+v, %v", me, err)
	}
	if d := (Account{Acct: "a@b.example"}).Domain(); d != "b.example" {
		t.Errorf("got %q", d)
	}
}

// describedServer answers what CheckServer asks. The address %s is its own.
func describedServer(t *testing.T, software, instance, issuer string) *Client {
	t.Helper()
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("sent the token")
		}
		body := map[string]string{
			"/nodeinfo/2.0":    software,
			"/api/v2/instance": instance,
			"/.well-known/oauth-authorization-server": `{"issuer":"` + strings.ReplaceAll(issuer, "%s", "http://"+r.Host) + `"}`,
		}[r.URL.Path]
		if body == "" {
			answers(404, `{"error":"x"}`)(w, r)
			return
		}
		answers(200, body)(w, r)
	})
	return client
}

func TestCheckServer(t *testing.T) {
	const mastodon = `{"software":{"name":"mastodon","version":"5.0.4"}}`
	client := describedServer(t, mastodon, instanceJSON, "%s/")
	if in, err := client.CheckServer(t.Context()); err != nil || in.AccountDomain != "example.com" {
		t.Errorf("got %+v, %v", in, err)
	}

	for name, c := range map[string]struct{ software, instance string }{
		"other software":                {`{"software":{"name":"gotosocial","version":"0.22"}}`, instanceJSON},
		"a fork":                        {`{"software":{"name":"Mastodon ","version":"5"}}`, instanceJSON},
		"an old release":                {mastodon, strings.Replace(instanceJSON, "12", "10", 1)},
		"software that calls itself so": {mastodon, strings.Replace(instanceJSON, `"mastodon"`, `"other"`, 1)},
	} {
		_, err := describedServer(t, c.software, c.instance, "%s").CheckServer(t.Context())
		var unsupported *UnsupportedError
		if !errors.As(err, &unsupported) || unsupported.Software == "" || unsupported.Version == "" {
			t.Errorf("%s: got %v", name, err)
		}
	}
	for _, issuer := range []string{"https://other.example/", "%s:1", "%s/path", "javascript:x"} {
		_, err := describedServer(t, mastodon, instanceJSON, issuer).CheckServer(t.Context())
		var other *OtherAddressError
		if !errors.As(err, &other) || other.Address == "" {
			t.Errorf("%s: got %v", issuer, err)
		}
	}

	for _, c := range [][3]string{
		{"", instanceJSON, "%s"}, {mastodon, "", "%s"},
		{`{}`, instanceJSON, "%s"}, {mastodon, `{}`, "%s"}, {mastodon, instanceJSON, ""},
	} {
		_, err := describedServer(t, c[0], c[1], c[2]).CheckServer(t.Context())
		checkError(t, err, ErrNotMastodon)
	}
}

func TestRegisterApp(t *testing.T) {
	body := `{"client_id":"id","client_secret":"` + secret + `"}`
	client, last := recorder(t, &body)
	app, err := client.RegisterApp(t.Context(), NewApp{"mikao", "https://m.example/back?a=b", []string{"read:x", "read:y"}})
	if err != nil || app.ClientID != "id" || app.Secret.Reveal() != secret {
		t.Errorf("got %+v, %v", app, err)
	}
	want := url.Values{"client_name": {"mikao"}, "redirect_uris": {"https://m.example/back?a=b"}, "scopes": {"read:x read:y"}}
	if last.method != "POST" || last.path != "/api/v1/apps" || !reflect.DeepEqual(last.form, want) || last.authorization != "" {
		t.Errorf("got %+v", last)
	}
	body = `{"client_id":"id"}`
	_, err = client.RegisterApp(t.Context(), NewApp{})
	checkError(t, err, ErrOutcomeUnknown)
}

func testApproval() Approval {
	return Approval{
		App: App{"id", NewSecret("app-" + secret)}, RedirectURI: "https://m.example/back", Scopes: []string{"read:x", "read:y"},
		State: NewSecret("state-" + secret), Verifier: NewSecret("verifier-" + secret),
	}
}

func TestApprovalURL(t *testing.T) {
	client, _ := fakeServer(t, answers(200, ""))
	a := testApproval()
	u, err := url.Parse(client.ApprovalURL(a))
	if err != nil {
		t.Fatal(err)
	}
	challenge := sha256.Sum256([]byte(a.Verifier.Reveal()))
	want := url.Values{
		"response_type": {"code"}, "client_id": {"id"}, "redirect_uri": {"https://m.example/back"}, "scope": {"read:x read:y"},
		"state": {a.State.Reveal()}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}, "force_login": {"true"},
	}
	if u.Scheme+"://"+u.Host != client.origin.String() || u.Path != "/oauth/authorize" || !reflect.DeepEqual(u.Query(), want) {
		t.Errorf("got %v", u)
	}
}

func TestRedeem(t *testing.T) {
	body := `{"access_token":"` + secret + `","scope":"read:x read:y","created_at":"odd"}`
	client, last := recorder(t, &body)
	a, code := testApproval(), NewSecret("code-"+secret)
	g, err := client.Redeem(t.Context(), a, code)
	if err != nil || g.Token.Reveal() != secret || !reflect.DeepEqual(g.Scopes, a.Scopes) {
		t.Errorf("got %+v, %v", g, err)
	}
	want := url.Values{
		"grant_type": {"authorization_code"}, "code": {code.Reveal()}, "redirect_uri": {a.RedirectURI}, "client_id": {"id"},
		"client_secret": {a.App.Secret.Reveal()}, "code_verifier": {a.Verifier.Reveal()},
	}
	if last.method != "POST" || last.path != "/oauth/token" || len(last.query) > 0 || !reflect.DeepEqual(last.form, want) || last.authorization != "" {
		t.Errorf("got %+v", last)
	}
	// A token that arrived must not get lost for what else is odd.
	body = `{"access_token":"` + secret + `","scope":7}`
	if g, err := client.Redeem(t.Context(), a, code); err != nil || g.Token.Reveal() != secret {
		t.Errorf("got %+v, %v", g, err)
	}

	repeating := `code-` + secret + ` app-` + secret + ` verifier-` + secret
	for _, c := range []struct {
		handler http.HandlerFunc
		kind    error
		code    string
	}{
		{answers(400, `{"error":"invalid_grant","error_description":"`+repeating+`"}`), ErrRefused, "invalid_grant"},
		{answers(401, `{"error":"invalid_client","error_description":"`+repeating+`"}`), ErrRefused, "invalid_client"},
		{answers(200, `{}`), ErrOutcomeUnknown, ""},
		{answers(502, ""), ErrOutcomeUnknown, ""},
		{hangUp, ErrOutcomeUnknown, ""},
	} {
		client, count := fakeServer(t, c.handler)
		_, err := client.Redeem(t.Context(), a, code)
		if e := checked(t, err, c.kind); e.Code != c.code {
			t.Errorf("got code %q, want %q", e.Code, c.code)
		}
		if n := count.Load(); n != 1 {
			t.Errorf("got %d requests", n)
		}
	}
}

func TestRevokeToken(t *testing.T) {
	body := `{}`
	client, last := recorder(t, &body)
	if err := changeCall(client); err != nil {
		t.Fatal(err)
	}
	want := url.Values{"token": {secret}, "client_id": {"client"}, "client_secret": {testApp.Secret.Reveal()}}
	if last.method != "POST" || last.path != "/oauth/revoke" || !reflect.DeepEqual(last.form, want) || last.authorization != "" {
		t.Errorf("got %+v", last)
	}
	client, _ = fakeServer(t, answers(403, `{"error":"unauthorized_client","error_description":"x"}`))
	if e := checked(t, changeCall(client), ErrRefused); e.Code != "unauthorized_client" {
		t.Errorf("got %+v", e)
	}
}
