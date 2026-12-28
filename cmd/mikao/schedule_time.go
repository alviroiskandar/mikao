package main

import (
	"fmt"
	"strings"
	"time"

	"mikao/internal/service"
)

const timeHelp = `A time is written as 2026-12-31T18:00+09:00, with the offset from UTC at its end,
or Z for UTC. Without an offset, the time zone of the system counts, which in a
container is mostly UTC; the command says how it took the time.`

const day = 24 * time.Hour

// parseTime reads a time as timeHelp describes it, and as formatTime prints
// it. assumed is true if it has no offset, so that local was taken.
func parseTime(text string, local *time.Location) (at time.Time, assumed bool, err error) {
	written := strings.Replace(strings.TrimSpace(text), " ", "T", 1)
	written = strings.ReplaceAll(written, " ", "")
	for _, layout := range []string{"2006-01-02T15:04Z07:00", "2006-01-02T15:04:05Z07:00"} {
		if at, err := time.Parse(layout, written); err == nil {
			return at, false, nil
		}
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05"} {
		if clock, err := time.Parse(layout, written); err == nil {
			at, err := timeIn(clock, local)
			return at, true, err
		}
	}
	return time.Time{}, false, &service.InputError{Field: "time", Problem: fmt.Sprintf("must be like 2026-12-31T18:00+09:00, not %q", text)}
}

// timeIn returns when the clocks of a place show what clock does in UTC.
// When clocks are changed, this can be never or twice. The library would
// choose something without a word.
func timeIn(clock time.Time, place *time.Location) (time.Time, error) {
	const layout = "2006-01-02T15:04:05"
	var found []time.Time
	for _, near := range []time.Duration{-day, day} {
		_, offset := clock.Add(near).In(place).Zone()
		at := clock.Add(-time.Duration(offset) * time.Second).In(place)
		if at.Format(layout) == clock.Format(layout) && (len(found) == 0 || !at.Equal(found[0])) {
			found = append(found, at)
		}
	}
	switch len(found) {
	case 0:
		return time.Time{}, &service.InputError{Field: "time", Problem: "does not exist, as the clocks of this system are put forward then; add an offset"}
	case 1:
		return found[0], nil
	}
	return time.Time{}, &service.InputError{Field: "time", Problem: fmt.Sprintf(
		"exists twice, as the clocks of this system are put back then; add the offset %s or %s",
		found[0].Format("-07:00"), found[1].Format("-07:00"))}
}
