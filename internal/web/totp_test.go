package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/redis/go-redis/v9"

	apitypes "mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/secret"
	"mikao/internal/service"
	"mikao/internal/totp"
)

// app is an authenticator app, with a clock that mikao shares.
type app struct {
	now    time.Time
	secret totp.Secret
}

func (a *app) code() string { return a.secret.Code(totp.Step(a.now)) }

// next waits for the next code.
func (a *app) next() string {
	a.now = a.now.Add(30 * time.Second)
	return a.code()
}

// wrong returns codes that are not right now, a different one for each i.
func (a *app) wrong(i int) string {
	step := totp.Step(a.now)
	n, _ := strconv.Atoi(a.secret.Code(step + 1000 + int64(i)))
	for {
		code := fmt.Sprintf("%06d", n)
		if code != a.secret.Code(step-1) && code != a.secret.Code(step) && code != a.secret.Code(step+1) {
			return code
		}
		n = (n + 1) % 1_000_000
	}
}

func newTOTPSite(t *testing.T, client *redis.Client) (*site, *app) {
	t.Helper()
	a := &app{now: time.Now()}
	path := filepath.Join(t.TempDir(), "key")
	if _, err := secret.CreateFile(path); err != nil {
		t.Fatal(err)
	}
	return newSite(t, client, service.WithMisskey(nil, secret.NewKeyring(path)),
		service.WithClock(func() time.Time { return a.now })), a
}

type recoveryAnswer struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

// protect turns the second login step on for whoever is logged in, and
// returns the recovery codes.
func (b *browser) protect(a *app) []string {
	b.site.t.Helper()
	t := b.site.t
	setup := decoded[struct{ Secret, URI string }](t, b.send("POST", "/api/v1/me/totp/secret", object("current", goodPassword)), http.StatusOK)
	var err error
	if a.secret, err = totp.ParseSecret(setup.Secret); err != nil {
		t.Fatal(err)
	}
	w := b.send("PUT", "/api/v1/me/totp", object("current", goodPassword, "secret", setup.Secret, "code", a.code()))
	return decoded[recoveryAnswer](t, w, http.StatusOK).RecoveryCodes
}

func (b *browser) tryCode(name, password, code string) *httptest.ResponseRecorder {
	b.site.t.Helper()
	return b.send("POST", "/api/v1/login", object("name", name, "password", password, "code", code))
}

func TestLoginWithCode(t *testing.T) {
	s, a := newTOTPSite(t, nil)
	first, other := s.browser().login(), s.browser().login()
	old := first.cookies[sessionCookie]
	recovery := first.protect(a)
	if len(recovery) != 10 || !first.loggedIn() || first.cookies[sessionCookie] == old {
		t.Errorf("got %d recovery codes, logged in: %v", len(recovery), first.loggedIn())
	}
	if other.loggedIn() {
		t.Error("a session from before goes on")
	}

	b := s.browser()
	for name, w := range map[string]*httptest.ResponseRecorder{
		"without a code": b.tryLogin("alice", goodPassword),
		"an empty one":   b.tryCode("alice", goodPassword, " "),
	} {
		checkError(t, name, w, http.StatusForbidden, "code_required")
		if len(w.Result().Cookies()) != 0 {
			t.Errorf("%s: got cookies", name)
		}
	}
	// Only with the right password does anybody learn of the second step.
	wrong := s.browser().tryLogin("nobody", "wrong").Body.String()
	for _, code := range []string{"", a.next(), recovery[0], "x"} {
		w := s.browser().tryCode("alice", "wrong", code)
		checkError(t, "wrong password", w, http.StatusForbidden, "wrong_login")
		if w.Body.String() != wrong {
			t.Errorf("the answer differs: %s", w.Body)
		}
	}
	w := b.tryCode("alice", goodPassword, a.wrong(0))
	checkError(t, "wrong code", w, http.StatusForbidden, "wrong_code")
	if len(w.Result().Cookies()) != 0 || b.loggedIn() {
		t.Error("a wrong code led somewhere")
	}

	code := a.code()
	w = b.tryCode("alice", goodPassword, code[:3]+" "+code[3:])
	if w.Code != http.StatusNoContent || !b.loggedIn() || w.Result().Cookies()[0].MaxAge != 30*24*3600 {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
	checkError(t, "used code", s.browser().tryCode("alice", goodPassword, code), http.StatusForbidden, "wrong_code")

	w = s.browser().tryCode("alice", goodPassword, recovery[0])
	if got := decoded[map[string]int](t, w, http.StatusOK); got["recoveryCodesLeft"] != 9 || len(w.Result().Cookies()) != 2 {
		t.Errorf("got %v with %v", got, w.Result().Cookies())
	}
	checkError(t, "used recovery code", s.browser().tryCode("alice", goodPassword, recovery[0]), http.StatusForbidden, "wrong_code")

	if strings.Contains(s.log.String(), a.secret.Text()) || strings.Contains(s.log.String(), recovery[0]) {
		t.Error("the log has a secret")
	}
}

func TestOwnTOTP(t *testing.T) {
	s, a := newTOTPSite(t, nil)
	b := s.browser().login()
	begin := func(password string) *httptest.ResponseRecorder {
		return b.send("POST", "/api/v1/me/totp/secret", object("current", password))
	}
	checkError(t, "wrong password", begin("wrong"), http.StatusForbidden, "wrong_password")
	setup := decoded[struct{ Secret, URI string }](t, begin(goodPassword), http.StatusOK)
	if u, err := url.Parse(setup.URI); err != nil || u.Path != "/mikao.example:alice" ||
		u.Query().Get("issuer") != "mikao.example" || u.Query().Get("secret") != setup.Secret {
		t.Errorf("got %s", setup.URI)
	}
	a.secret, _ = totp.ParseSecret(setup.Secret)
	enable := func(code string) *httptest.ResponseRecorder {
		return b.send("PUT", "/api/v1/me/totp", object("current", goodPassword, "secret", setup.Secret, "code", code))
	}
	for i := range 15 { // Not a guess, so it does not count.
		w := enable(a.wrong(i))
		checkError(t, "wrong code", w, http.StatusUnprocessableEntity, "invalid")
		contains(t, w.Body.String(), `"field":"code"`, "The code does not fit.")
	}
	if w := s.browser().tryLogin("alice", goodPassword); w.Code != http.StatusNoContent {
		t.Errorf("on before it was confirmed: got %d", w.Code)
	}
	codes := decoded[recoveryAnswer](t, enable(a.code()), http.StatusOK).RecoveryCodes
	checkError(t, "again", enable(a.next()), http.StatusConflict, "totp_on")

	post := func(path, password, code string) *httptest.ResponseRecorder {
		return b.send("POST", "/api/v1/me/"+path, object("current", password, "code", code))
	}
	change := func(code string) *httptest.ResponseRecorder {
		return b.send("PUT", "/api/v1/me/password", object("current", goodPassword, "password", newPassword, "code", code))
	}
	for _, path := range []string{"totp/disable", "recovery-codes"} {
		checkError(t, path, post(path, goodPassword, ""), http.StatusForbidden, "code_required")
		checkError(t, path, post(path, goodPassword, a.wrong(0)), http.StatusForbidden, "wrong_code")
		checkError(t, path, post(path, "wrong", a.code()), http.StatusForbidden, "wrong_password")
	}
	checkError(t, "password", change(""), http.StatusForbidden, "code_required")
	checkError(t, "password", change(a.wrong(0)), http.StatusForbidden, "wrong_code")

	renewed := decoded[recoveryAnswer](t, post("recovery-codes", goodPassword, a.code()), http.StatusOK).RecoveryCodes
	if len(renewed) != 10 || renewed[0] == codes[0] || !b.loggedIn() {
		t.Errorf("got %d codes, logged in: %v", len(renewed), b.loggedIn())
	}
	checkError(t, "old recovery code", s.browser().tryCode("alice", goodPassword, codes[0]), http.StatusForbidden, "wrong_code")
	if w := post("totp/disable", goodPassword, renewed[0]); w.Code != http.StatusNoContent || !b.loggedIn() {
		t.Errorf("off: got %d %s", w.Code, w.Body)
	}
	if w := s.browser().tryLogin("alice", goodPassword); w.Code != http.StatusNoContent {
		t.Errorf("without it: got %d %s", w.Code, w.Body)
	}
	checkError(t, "off again", post("totp/disable", goodPassword, renewed[1]), http.StatusConflict, "totp_off")
	b.protect(a)
	if w := change(a.next()); w.Code != http.StatusNoContent || !b.loggedIn() {
		t.Errorf("password: got %d %s", w.Code, w.Body)
	}
}

func TestAdministratorTurnsTOTPOff(t *testing.T) {
	s, a := newTOTPSite(t, nil)
	s.browser().login().protect(a)
	s.add("admin", authz.Admin)
	admin := s.browser().loginAs("admin")
	path := adminUsers + "/" + s.alice.ID.String()
	// It stays when the password is reset, and only its state shows.
	reset := decoded[apitypes.UserWithPassword](t, admin.send("POST", path+"/reset-password", ""), http.StatusOK)
	if !reset.TOTP {
		t.Error("the reset has turned it off")
	}
	checkError(t, "after the reset", s.browser().tryLogin("alice", reset.Password), http.StatusForbidden, "code_required")
	w := admin.send("GET", pagesAPI+"/admin/users/"+s.alice.ID.String(), "")
	contains(t, w.Body.String(), `"totp":true`, `"disableTotp":true`)
	if strings.Contains(w.Body.String(), "ecovery") {
		t.Errorf("the page says more than that it is on: %s", w.Body)
	}
	if got := decoded[apitypes.User](t, admin.send("POST", path+"/disable-totp", ""), http.StatusOK); got.TOTP {
		t.Error("it is still on")
	}
	if w := s.browser().tryLogin("alice", reset.Password); w.Code != http.StatusNoContent {
		t.Errorf("got %d %s", w.Code, w.Body)
	}
}

// Without MIKAO_ORIGIN, the host is the one that the browser asks for.
func TestIssuerWithoutOrigin(t *testing.T) {
	r := httptest.NewRequest("POST", "http://127.0.0.1:8080/", nil)
	for origin, want := range map[string]string{"": "127.0.0.1:8080", "https://mikao.example:8443": "mikao.example:8443"} {
		if got := (&account{origin: origin}).host(r); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestCodeThrottling(t *testing.T) {
	for name, client := range map[string]*redis.Client{
		"with Redis": testRedis(t), "Redis down": redisAt(t, "redis://127.0.0.1:1"), "without Redis": nil,
	} {
		t.Run(name, func(t *testing.T) {
			s, a := newTOTPSite(t, client)
			network := "2001:db8:" + strings.ReplaceAll(uuid.New().String()[24:], "-", "")[:4]
			user := "u" + uuid.New().String()[:8]
			s.add(user, authz.User)
			from := func(subnet int) *browser {
				b := s.browser()
				b.address = fmt.Sprintf("[%s:%x::1]:99", network, subnet)
				return b
			}
			home := from(0).loginAs(user)
			recovery := home.protect(a)

			// Strangers without the password cannot use up the limit.
			for i := range 15 {
				checkError(t, "stranger", from(100+i).tryCode(user, "wrong", a.wrong(i)), http.StatusForbidden, "wrong_login")
			}
			// Whoever knows it gets ten guesses, from however many addresses.
			for i := range 10 {
				guess := a.wrong(i)
				if i%2 == 1 { // Recovery codes count alike.
					guess = "AAAA-BBBB-CCCC-DDDD-EEEE-FFFF"
				}
				checkError(t, "guess", from(1+i).tryCode(user, goodPassword, guess), http.StatusForbidden, "wrong_code")
			}
			checkError(t, "right code", from(50).tryCode(user, goodPassword, a.next()), http.StatusTooManyRequests, "throttled")
			checkError(t, "right recovery code", from(51).tryCode(user, goodPassword, recovery[0]), http.StatusTooManyRequests, "throttled")

			// The user gets into the browser they know, and what was refused
			// has used up neither code.
			home.send("POST", "/api/v1/logout", "")
			if w := home.tryCode(user, goodPassword, a.code()); w.Code != http.StatusNoContent {
				t.Fatalf("known browser: got %d %s", w.Code, w.Body)
			}
			// It has a limit too.
			home.send("POST", "/api/v1/logout", "")
			for i := range 10 {
				checkError(t, "guess at home", home.tryCode(user, goodPassword, a.wrong(i)), http.StatusForbidden, "wrong_code")
			}
			checkError(t, "at home", home.tryCode(user, goodPassword, a.next()), http.StatusTooManyRequests, "throttled")
		})
	}
}

// Guesses in a session do not keep the user from logging in.
func TestCodeThrottlingInASession(t *testing.T) {
	s, a := newTOTPSite(t, nil)
	b := s.browser().login()
	b.protect(a)
	other := s.browser()
	other.address = "198.51.100.7:99"
	if w := other.tryCode("alice", goodPassword, a.next()); w.Code != http.StatusNoContent {
		t.Fatal(w.Code)
	}
	disable := func(b *browser, code string) *httptest.ResponseRecorder {
		return b.send("POST", "/api/v1/me/totp/disable", object("current", goodPassword, "code", code))
	}
	for i := range 10 {
		checkError(t, "guess", disable(b, a.wrong(i)), http.StatusForbidden, "wrong_code")
	}
	checkError(t, "right code", disable(b, a.next()), http.StatusTooManyRequests, "throttled")
	login := s.browser()
	login.address = "198.51.100.8:99"
	if w := login.tryCode("alice", goodPassword, a.code()); w.Code != http.StatusNoContent {
		t.Errorf("a login: got %d %s", w.Code, w.Body)
	}
}

func TestCodeLimits(t *testing.T) {
	user, browser := uuid.New(), config.NewSecret("token")
	for _, limits := range [][]limit{codeLimits(user, browser, false), codeLimits(user, browser, true), sessionCodeLimits(user)} {
		day := limits[1]
		// Three codes are right at any time.
		if perYear := float64(day.max) * float64(365*24*time.Hour/day.window) * 3e-6; perYear > 0.05 {
			t.Errorf("%s: somebody who goes on for a year has a chance of %.2f", day.key, perYear)
		}
		if strings.Contains(day.key, "token") {
			t.Errorf("the key %s has the token", day.key)
		}
	}
	if codeLimits(user, browser, false)[0].key == codeLimits(user, browser, true)[0].key {
		t.Error("a known browser shares its limit with others")
	}
}
