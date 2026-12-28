// Package config reads mikao's settings from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"strings"
)

// Config holds the settings of a running mikao.
type Config struct {
	// Listen is the address the web server listens on.
	Listen string
	// LogLevel is the least severe level that is logged.
	LogLevel slog.Level
	// DevMisskeyHosts lists Misskey servers for development, which may
	// use plain HTTP and private addresses: host:port, comma-separated.
	DevMisskeyHosts string
	MisskeyProxy    MisskeyProxy
	Database        Database
	// KeyFile holds the keys that encrypt stored access tokens. It may be
	// empty for what needs none of them.
	KeyFile string
	Redis   Redis
	// Origin is the scheme and host under which browsers reach mikao,
	// such as https://mikao.example. It may be empty.
	Origin string
	// TrustedProxies are the reverse proxies whose word is taken for
	// where a request came from.
	TrustedProxies []netip.Prefix
	// RendererURL is the scheme and host of the renderer. If it is empty,
	// browsers render every page.
	RendererURL string
}

// Load reads the configuration through getenv, normally os.Getenv.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{Listen: Listen(getenv)}
	if v := getenv("MIKAO_LOG_LEVEL"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			return Config{}, fmt.Errorf("MIKAO_LOG_LEVEL: %w", err)
		}
	}
	var err error
	if cfg.Origin, err = PublicOrigin(getenv("MIKAO_ORIGIN")); err != nil {
		return Config{}, fmt.Errorf("MIKAO_ORIGIN: %w", err)
	}
	if cfg.TrustedProxies, err = proxies(getenv("MIKAO_TRUSTED_PROXIES")); err != nil {
		return Config{}, fmt.Errorf("MIKAO_TRUSTED_PROXIES: %w", err)
	}
	if cfg.RendererURL, err = origin(getenv("MIKAO_RENDERER_URL")); err != nil {
		return Config{}, fmt.Errorf("MIKAO_RENDERER_URL: %w", err)
	}
	cfg.DevMisskeyHosts = getenv("MIKAO_DEV_MISSKEY_HOSTS")
	if cfg.MisskeyProxy, err = loadMisskeyProxy(getenv); err != nil {
		return Config{}, err
	}
	cfg.KeyFile = KeyFile(getenv)
	if cfg.Database, err = loadDatabase(getenv); err != nil {
		return Config{}, err
	}
	if cfg.Redis, err = loadRedis(getenv); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Listen returns Config.Listen alone, for commands that work without the
// rest.
func Listen(getenv func(string) string) string {
	if v := getenv("MIKAO_LISTEN"); v != "" {
		return v
	}
	return "127.0.0.1:8080"
}

// KeyFile returns Config.KeyFile alone, for commands that work without
// the rest.
func KeyFile(getenv func(string) string) string { return getenv("MIKAO_KEY_FILE") }

// PublicOrigin checks that v is empty or an origin under which browsers
// can use mikao, and returns it without a final slash.
func PublicOrigin(v string) (string, error) {
	v, err := origin(v)
	if err != nil {
		return "", err
	}
	return v, checkSecure(v)
}

// origin checks that v is empty or a URL of only a scheme and a host.
func origin(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	u, err := url.Parse(v)
	if err != nil {
		return "", err
	}
	bare := url.URL{Scheme: u.Scheme, Host: u.Host}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		(v != bare.String() && v != bare.String()+"/") {
		return "", fmt.Errorf("%q is not of the form https://host", v)
	}
	return bare.String(), nil
}

// checkSecure refuses an origin at which nobody could log in: browsers
// keep the session's cookie only with HTTPS or on their own machine.
func checkSecure(origin string) error {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" {
		return err
	}
	host := u.Hostname()
	address, err := netip.ParseAddr(host)
	if host == "localhost" || strings.HasSuffix(host, ".localhost") || err == nil && address.IsLoopback() {
		return nil
	}
	return fmt.Errorf("%q must use https, only localhost may do without", origin)
}
