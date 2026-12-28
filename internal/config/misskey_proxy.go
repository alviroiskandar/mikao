package config

import (
	"errors"
	"fmt"
	"net/url"
)

// MisskeyProxy is a SOCKS5 proxy through which mikao reaches some Misskey
// servers. It is not used if Address is empty.
type MisskeyProxy struct {
	Address  string // host:port
	Username string
	Password Secret
	Hosts    string // comma-separated
}

func loadMisskeyProxy(getenv func(string) string) (MisskeyProxy, error) {
	const name = "MIKAO_MISSKEY_PROXY"
	hosts := getenv(name + "_HOSTS")
	text, err := loadSecret(getenv, name)
	if err != nil {
		return MisskeyProxy{}, err
	}
	if text.Reveal() == "" && hosts == "" {
		return MisskeyProxy{}, nil
	}
	if text.Reveal() == "" || hosts == "" {
		return MisskeyProxy{}, fmt.Errorf("%s and %s_HOSTS need each other", name, name)
	}
	p, err := parseProxy(text.Reveal())
	if err != nil {
		return MisskeyProxy{}, fmt.Errorf("%s: %w", name, err)
	}
	p.Hosts = hosts
	return p, nil
}

// parseProxy does not quote the URL in errors, as it can have a password.
func parseProxy(text string) (MisskeyProxy, error) {
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "socks5" || u.Hostname() == "" || u.Port() == "" ||
		u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.Fragment != "" {
		return MisskeyProxy{}, errors.New("not a URL like socks5://user:password@host:1080")
	}
	password, _ := u.User.Password()
	return MisskeyProxy{Address: u.Host, Username: u.User.Username(), Password: NewSecret(password)}, nil
}
