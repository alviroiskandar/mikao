package config

import (
	"strings"
	"testing"
)

func TestLoadRedis(t *testing.T) {
	cfg, err := loadRedis(env(map[string]string{
		"MIKAO_REDIS_URL": "rediss://mikao@redis:6379/1", "MIKAO_REDIS_PASSWORD": "hunter2",
	}))
	if want := (Redis{"rediss://mikao@redis:6379/1", NewSecret("hunter2")}); err != nil || cfg != want {
		t.Errorf("got %+v, %v", cfg, err)
	}
}

func TestLoadRedisRefuses(t *testing.T) {
	for _, v := range []string{
		"redis", "http://redis", "redis://", "redis:6379",
		"redis://:hunter2@redis", "redis://redis?password=hunter2", "redis://redis:hunter2",
	} {
		_, err := Load(env(map[string]string{"MIKAO_DATABASE_URL": "postgres://db/mikao", "MIKAO_REDIS_URL": v}))
		if err == nil || !strings.Contains(err.Error(), "MIKAO_REDIS_URL") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: got error %v", v, err)
		}
	}
}
