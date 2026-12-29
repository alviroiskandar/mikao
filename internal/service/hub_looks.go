package service

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"time"

	"mikao/internal/misskey"
)

// looks is what an upstream asks for by itself, from a server that does not
// tell all; see Abilities.TellsAll. It is under the lock of the hub.
type looks struct {
	// lookedAt is when each watched note was asked for the last time, and told
	// what the streams were told of it then.
	lookedAt map[string]time.Time
	told     map[string][sha256.Size]byte
	// alone are watched notes that are not asked for any more: boosts, which do
	// not change, and those that the server gives only one by one or not at all.
	alone map[string]bool
	// calls counts those for new notes since callsSince.
	calls      int
	callsSince time.Time
}

func newLooks() looks {
	return looks{lookedAt: map[string]time.Time{}, told: map[string][sha256.Size]byte{}, alone: map[string]bool{}}
}

// mayAsk reports whether there is time and room for another call about a new
// note, and counts it.
func (up *upstream) mayAsk() bool {
	if up.received.isHalfFull() {
		return false // It would end with the WebSocket closed.
	}
	up.hub.mu.Lock()
	defer up.hub.mu.Unlock()
	if now := time.Now(); now.Sub(up.callsSince) >= up.hub.streams.times.Look {
		up.calls, up.callsSince = 0, now
	}
	up.calls++
	return up.calls <= newAtOnce
}

// lookAgain asks from time to time how the watched notes are, as the server does
// not tell of everything that changes.
func (up *upstream) lookAgain(ctx context.Context) error {
	if up.account.can().TellsAll {
		return nil
	}
	times := up.hub.streams.times
	for {
		if err := sleep(ctx, times.Look); err != nil {
			return err
		}
		for ids := range slices.Chunk(up.lookedAtFirst(), notesAtOnce) {
			if err := up.look(ctx, ids); err != nil {
				return err
			}
			if err := sleep(ctx, times.Pace); err != nil {
				return err
			}
		}
	}
}

// lookedAtFirst returns the watched notes that were not asked for the longest,
// as many as are asked for in one round.
func (up *upstream) lookedAtFirst() []string {
	h := up.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	isGone := func(id string) bool { return h.notes[id] == 0 }
	maps.DeleteFunc(up.lookedAt, func(id string, _ time.Time) bool { return isGone(id) })
	maps.DeleteFunc(up.told, func(id string, _ [sha256.Size]byte) bool { return isGone(id) })
	maps.DeleteFunc(up.alone, func(id string, _ bool) bool { return isGone(id) })
	var ids []string
	for id := range h.notes {
		if !up.alone[id] {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		return cmp.Or(up.lookedAt[a].Compare(up.lookedAt[b]), compareIDs(b, a)) // The newest first.
	})
	ids = ids[:min(len(ids), looksAtOnce*notesAtOnce)]
	for _, id := range ids {
		up.lookedAt[id] = time.Now()
	}
	return ids
}

// look tells how some notes are now, if that is another state than before. The
// error is that the key was refused, or that of ctx.
func (up *upstream) look(ctx context.Context, ids []string) error {
	limited, cancel := context.WithTimeout(ctx, countTime)
	defer cancel()
	notes, err := up.account.NotesNow(limited, ids)
	switch {
	case errors.Is(err, misskey.ErrKeyRefused):
		return err
	case err != nil:
		return ctx.Err() // It asks again later.
	}
	if err := up.account.complete(ctx, notes); err != nil {
		return err
	}
	missing := map[string]bool{}
	for _, id := range ids {
		missing[id] = true
	}
	for i := range notes {
		id := notes[i].ID
		if !missing[id] {
			continue
		}
		delete(missing, id)
		if notes[i].IsPureRenote() {
			up.leaveAlone(id)
		} else if up.isNews(id, notes[i]) {
			up.hub.tellAll(StreamEvent{Kind: StreamNoteChanged, NoteID: id, Note: &notes[i]}, changedSize, watches(id))
		}
	}
	for id := range missing {
		// It can be deleted, but also by somebody whom the account mutes.
		if !up.mayAsk() {
			continue
		}
		if err := up.passChanged(ctx, id); err != nil {
			return err
		}
		up.leaveAlone(id)
	}
	return nil
}

func (up *upstream) leaveAlone(id string) {
	up.hub.mu.Lock()
	defer up.hub.mu.Unlock()
	up.alone[id] = true
}

// isNews reports whether the streams were not told of a note as it is now.
func (up *upstream) isNews(id string, n misskey.Note) bool {
	data, err := json.Marshal(n)
	if err != nil {
		return true
	}
	now := sha256.Sum256(data)
	up.hub.mu.Lock()
	defer up.hub.mu.Unlock()
	if before, ok := up.told[id]; ok && before == now {
		return false
	}
	up.told[id] = now
	return true
}
