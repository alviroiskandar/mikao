//go:build misskey

package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"mikao/internal/misskey"
	"mikao/internal/service"
)

func TestMisskeyFollowTimeline(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		t.Cleanup(m.CloseStreams)
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		first := m.post(map[string]any{"text": "first"})
		second := m.post(map[string]any{"text": "second"})
		var third string
		told := []string{}
		enough := errors.New("enough")
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		err = m.FollowTimeline(ctx, m.actor, c.ID, service.TimelineHome, first, func(arrived service.Followed[misskey.Note]) error {
			told = append(told, noteIDs(arrived.Items)...)
			if len(told) == 1 {
				third = m.post(map[string]any{"text": "third"})
			}
			if len(told) == 2 {
				return enough
			}
			return nil
		})
		wantError(t, "the end", err, enough)
		wantIDs(t, "followed", told, second, third)
	})
}
