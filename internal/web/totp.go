package web

import (
	"net/http"
	"net/url"

	"mikao/internal/config"
	"mikao/internal/service"
)

// The operations on one's own second login step. The secret of the app and
// the recovery codes are only in the answers here, and never in the data of
// a page, which the renderer sees.

// proofLimits returns the limits for an attempt to prove who one is in a
// session, by the password and, if one has a second login step, a code.
func (a *account) proofLimits(r *http.Request, login service.Login) []limit {
	limits := passwordLimits(login.User.ID, a.addresses.client(r))
	if login.User.TOTP {
		limits = append(limits, sessionCodeLimits(login.SessionID)...)
	}
	return limits
}

// appSecret is what an app needs to make codes, as text and for a QR code.
type appSecret struct {
	Secret string `json:"secret"`
	URI    string `json:"uri"`
}

// beginTOTP answers with a secret for the app. Nothing is stored yet.
func (a *account) beginTOTP(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Current string `json:"current"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	var setup service.TOTPSetup
	err := a.throttle.try(r.Context(), a.proofLimits(r, login), func() (err error) {
		setup, err = a.service.BeginTOTP(r.Context(), login.Actor(), config.NewSecret(input.Current), a.host(r))
		return err
	})
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, appSecret{setup.Secret.Reveal(), setup.URI.Reveal()})
}

// host returns the name under which people know this mikao, for the list in
// their app.
func (a *account) host(r *http.Request) string {
	if u, err := url.Parse(a.origin); err == nil && u.Host != "" {
		return u.Host
	}
	return r.Host
}

// enableTOTP takes the secret from beginTOTP back.
func (a *account) enableTOTP(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var input struct {
		Current string `json:"current"`
		Secret  string `json:"secret"`
		Code    string `json:"code"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	var started service.NewSession
	var codes []config.Secret
	err := a.throttle.try(r.Context(), a.proofLimits(r, login), func() (err error) {
		started, codes, err = a.service.EnableTOTP(r.Context(), login.Actor(), config.NewSecret(input.Current),
			config.NewSecret(input.Secret), config.NewSecret(input.Code), a.client(r), cookie(r, browserCookie))
		return err
	})
	if err != nil {
		return err
	}
	setCookie(w, sessionCookie, started.Token, service.SessionMaxAge)
	return writeRecoveryCodes(w, codes)
}

func (a *account) disableTOTP(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var started service.NewSession
	err := a.withProof(w, r, login, func(proof service.Proof) (err error) {
		started, err = a.service.DisableOwnTOTP(r.Context(), login.Actor(), proof, a.client(r))
		return err
	})
	if err != nil {
		return err
	}
	setCookie(w, sessionCookie, started.Token, service.SessionMaxAge)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (a *account) renewRecoveryCodes(w http.ResponseWriter, r *http.Request, login service.Login) error {
	var codes []config.Secret
	err := a.withProof(w, r, login, func(proof service.Proof) (err error) {
		codes, err = a.service.RenewRecoveryCodes(r.Context(), login.Actor(), proof)
		return err
	})
	if err != nil {
		return err
	}
	return writeRecoveryCodes(w, codes)
}

// withProof runs an operation with the password and code in a request.
func (a *account) withProof(w http.ResponseWriter, r *http.Request, login service.Login, run func(service.Proof) error) error {
	var input struct {
		Current string `json:"current"`
		Code    string `json:"code"`
	}
	if err := decode(w, r, &input); err != nil {
		return err
	}
	return a.throttle.try(r.Context(), a.proofLimits(r, login), func() error {
		return run(service.Proof{Password: config.NewSecret(input.Current), Code: config.NewSecret(input.Code)})
	})
}

type recoveryCodes struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

func writeRecoveryCodes(w http.ResponseWriter, codes []config.Secret) error {
	texts := make([]string, len(codes))
	for i, code := range codes {
		texts[i] = code.Reveal()
	}
	return writeJSON(w, http.StatusOK, recoveryCodes{texts})
}
