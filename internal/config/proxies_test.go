package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestTrustedProxies(t *testing.T) {
	load := func(v string) (Config, error) {
		return Load(env(map[string]string{"MIKAO_DATABASE_URL": "postgres://db/mikao", "MIKAO_TRUSTED_PROXIES": v}))
	}
	for v, want := range map[string]string{
		"":                                   "[]",
		"192.0.2.1":                          "[192.0.2.1/32]",
		" 10.1.2.3/8 , 2001:db8::1,fd00::/8": "[10.0.0.0/8 2001:db8::1/128 fd00::/8]",
	} {
		if cfg, err := load(v); err != nil || fmt.Sprint(cfg.TrustedProxies) != want {
			t.Errorf("%q: got %v, %v", v, cfg.TrustedProxies, err)
		}
	}
	for _, v := range []string{"proxy", "10.0.0.0/33", "0.0.0.0/0", "::/0", "fe80::1%eth0", "::ffff:10.0.0.1"} {
		if _, err := load(v); err == nil || !strings.Contains(err.Error(), "MIKAO_TRUSTED_PROXIES") {
			t.Errorf("%q: got error %v", v, err)
		}
	}
}
