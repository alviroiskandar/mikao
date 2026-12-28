package service

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"mikao/internal/misskey"
)

// TimelineName names one of Misskey's timelines.
type TimelineName string

// The timelines. The social one joins the home and local ones.
const (
	TimelineHome   TimelineName = "home"
	TimelineLocal  TimelineName = "local"
	TimelineSocial TimelineName = "social"
	TimelineGlobal TimelineName = "global"
)

// Timelines are all of them, in the order to show them in.
var Timelines = []TimelineName{TimelineHome, TimelineLocal, TimelineSocial, TimelineGlobal}

// Values returns Timelines as text, for the TypeScript of the pages.
func (TimelineName) Values() []string {
	values := make([]string, 0, len(Timelines))
	for _, name := range Timelines {
		values = append(values, string(name))
	}
	return values
}

// timelineOff are Misskey's codes for a timeline that is turned off.
var timelineOff = []string{"LTL_DISABLED", "STL_DISABLED", "GTL_DISABLED"}

// ReadTimeline returns a part of a timeline as an account sees it. The
// error is ErrTimelineOff if the server or a role of the account turns the
// timeline off.
//
// It makes one call to the server, and a second one to find what follows a
// note that is older than the MaxNotes newest. Replies can be missing then.
func (s *Service) ReadTimeline(ctx context.Context, actor Actor, id uuid.UUID, name TimelineName, r NotesRequest) (NotePage, error) {
	// Before the use is recorded.
	if !slices.Contains(Timelines, name) {
		return NotePage{}, &InputError{"timeline", "must be home, local, social or global"}
	}
	if _, err := r.paging(); err != nil {
		return NotePage{}, err
	}
	var page NotePage
	err := s.useConnection(ctx, actor, id, ActionConnectionReadTimeline, func(ctx context.Context, a *activeAccount) (err error) {
		ask := map[TimelineName]noteList{
			TimelineHome:   a.HomeTimeline,
			TimelineLocal:  a.LocalTimeline,
			TimelineSocial: a.SocialTimeline,
			TimelineGlobal: a.GlobalTimeline,
		}[name]
		page, err = a.notes(ctx, r, following(ask))
		return err
	})
	var refused *misskey.Error
	if errors.As(err, &refused) && slices.Contains(timelineOff, refused.Code) {
		return NotePage{}, ErrTimelineOff
	}
	if err != nil {
		return NotePage{}, err
	}
	return page, nil
}

// following makes a timeline answer what follows a note with the same
// notes that its newest part has. Misskey itself answers that from its
// database, where it leaves out replies that the newest part shows, and an
// administrator can keep timelines from being read from there at all. So
// the newest notes are asked for, and Misskey only if they do not reach
// back to the note.
func following(ask noteList) noteList {
	return func(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
		if p.SinceID == "" {
			return ask(ctx, p)
		}
		recent, err := ask(ctx, misskey.Paging{Limit: MaxNotes})
		if err != nil {
			return recent, err
		}
		// Misskey itself orders ids as text.
		if recent.Last > p.SinceID {
			answer, err := ask(ctx, p)
			if err != nil || answer.Last != "" {
				return answer, err
			}
		}
		var answer misskey.Page[misskey.Note]
		slices.Reverse(recent.Items)
		for _, n := range recent.Items {
			if n.ID > p.SinceID && len(answer.Items) < p.Limit {
				answer.Items = append(answer.Items, n)
				answer.Last = n.ID
			}
		}
		return answer, nil
	}
}
