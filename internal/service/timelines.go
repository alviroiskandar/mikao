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

var errTimelineName = &InputError{"timeline", "must be home, local, social or global"}

// ReadTimeline returns a part of a timeline as an account sees it. The
// error is ErrTimelineOff if the server or a role of the account turns the
// timeline off.
//
// It makes one call to the server, and a second one to find what follows a
// note that is older than the MaxNotes newest. Replies can be missing then.
func (s *Service) ReadTimeline(ctx context.Context, actor Actor, id uuid.UUID, name TimelineName, r NotesRequest) (NotePage, error) {
	// Before the use is recorded.
	ask, err := timelineList(name)
	if err != nil {
		return NotePage{}, err
	}
	if _, err := r.paging(); err != nil {
		return NotePage{}, err
	}
	var page NotePage
	err = s.useConnection(ctx, actor, id, ActionConnectionReadTimeline, func(ctx context.Context, a *activeAccount) (err error) {
		if !slices.Contains(a.can().Timelines, name) {
			return ErrNoTimeline
		}
		page, err = a.notes(ctx, r, ask(a))
		return err
	})
	if err != nil {
		return NotePage{}, timelineError(err)
	}
	return page, nil
}

// timelineList returns how to ask for a timeline.
func timelineList(name TimelineName) (func(*activeAccount) noteList, error) {
	ask, ok := map[TimelineName]func(*activeAccount) noteList{
		TimelineHome:   func(a *activeAccount) noteList { return a.HomeTimeline },
		TimelineLocal:  func(a *activeAccount) noteList { return a.LocalTimeline },
		TimelineSocial: func(a *activeAccount) noteList { return a.SocialTimeline },
		TimelineGlobal: func(a *activeAccount) noteList { return a.GlobalTimeline },
	}[name]
	if !ok {
		return nil, errTimelineName
	}
	return ask, nil
}

// timelineError tells if a timeline is turned off.
func timelineError(err error) error {
	var refused *misskey.Error
	if errors.As(err, &refused) && slices.Contains(timelineOff, refused.Code) {
		return ErrTimelineOff
	}
	return err
}
