package api

import (
	"strings"
	"time"

	"mikao/internal/service"
)

// ScheduledPost is a post for later.
type ScheduledPost struct {
	ID string `json:"id"`
	// Account is <user>@<host> of the one that posts it.
	Account string                 `json:"account"`
	State   service.ScheduledState `json:"state"`
	At      time.Time              `json:"at"`
	// Version changes with the content, the time and the outcome. Whoever
	// changes the post in the web interface names the one they have seen.
	Version int64 `json:"version"`
	// Post is null once it was posted or cancelled. Files and Recipients
	// describe those that it has only ids for.
	Post       *service.Post                `json:"post"`
	Files      []service.ScheduledFile      `json:"files"`
	Recipients []service.ScheduledRecipient `json:"recipients"`
	// Problem is why it failed or is unknown, why it was not sent at its time
	// but waits for another try, or what is wrong with the posted note. It is null if there is none.
	Problem *ScheduleProblem `json:"problem"`
	// RetryAt is the time of that, or null.
	RetryAt *time.Time `json:"retryAt"`
	// NoteID is the note that it became, or empty if that is not known.
	NoteID    string    `json:"noteId"`
	CreatedAt time.Time `json:"createdAt"`
	// ChangedAt is when a posted one was posted.
	ChangedAt time.Time `json:"changedAt"`
	// OwnText means that others were scheduled with it that have another text.
	OwnText bool `json:"ownText"`
	// Together has all that were scheduled with it, itself included, with
	// other accounts. It is empty if there are none, and in the answer to a
	// change.
	Together []ScheduledTogether `json:"together"`
}

// ScheduledTogether is one of the posts that several accounts were scheduled
// to post together.
type ScheduledTogether struct {
	ID string `json:"id"`
	// Connection is the id of the account.
	Connection string                 `json:"connection"`
	Account    string                 `json:"account"`
	State      service.ScheduledState `json:"state"`
	At         time.Time              `json:"at"`
	Version    int64                  `json:"version"`
	OwnText    bool                   `json:"ownText"`
	// Text is empty once it was posted or cancelled.
	Text string `json:"text"`
	// Problem is a sentence, or empty.
	Problem string `json:"problem"`
	NoteID  string `json:"noteId"`
}

// ScheduleProblem says why something was not posted as planned.
type ScheduleProblem struct {
	Code service.ScheduleProblem `json:"code"`
	// Message is a sentence for people.
	Message string `json:"message"`
}

// NewScheduledPost presents a scheduled post of a connection.
func NewScheduledPost(c service.Connection, p service.ScheduledPost) ScheduledPost {
	result := ScheduledPost{
		ID: p.ID.String(), Account: c.Address(), State: p.State, At: p.At.UTC(), Version: p.Version,
		Files: []service.ScheduledFile{}, Recipients: []service.ScheduledRecipient{},
		NoteID: p.NoteID, CreatedAt: p.CreatedAt.UTC(), ChangedAt: p.ChangedAt.UTC(),
		Together: []ScheduledTogether{},
	}
	for _, one := range p.Together {
		result.Together = append(result.Together, ScheduledTogether{
			ID: one.ID.String(), Connection: one.ConnectionID.String(), Account: one.Address, State: one.State, At: one.At.UTC(),
			Version: one.Version, OwnText: one.OwnText, Text: one.Text, Problem: one.Problem.Explain(), NoteID: one.NoteID,
		})
	}
	if p.Content != nil {
		post := p.Content.Post
		post.FileIDs, post.RecipientIDs = notNull(post.FileIDs), notNull(post.RecipientIDs)
		result.Post, result.OwnText = &post, p.Content.OwnText
		result.Files, result.Recipients = notNull(p.Content.Files), notNull(p.Content.Recipients)
	}
	if p.Problem != "" {
		message := strings.TrimSpace(c.Abilities().Words.Say(p.Problem.Explain()) + " " + p.ProblemDetail)
		result.Problem = &ScheduleProblem{p.Problem, message}
	}
	if p.State == service.ScheduledPending && p.NextTry.After(p.At) {
		at := p.NextTry.UTC()
		result.RetryAt = &at
	}
	return result
}

// ScheduledPosts are those of an account.
type ScheduledPosts struct {
	// Waiting has those that were neither posted nor cancelled, by their
	// time. Failed and unknown ones are among them.
	Waiting []ScheduledPost `json:"waiting"`
	// Posted has those that were posted lately, the last first, but before
	// them those with a problem.
	Posted []ScheduledPost `json:"posted"`
}

// NewScheduledPosts presents the scheduled posts of a connection.
func NewScheduledPosts(c service.Connection, list service.ScheduledPosts) ScheduledPosts {
	result := ScheduledPosts{Waiting: []ScheduledPost{}, Posted: []ScheduledPost{}}
	for _, p := range list.Waiting {
		result.Waiting = append(result.Waiting, NewScheduledPost(c, p))
	}
	for _, p := range list.Posted {
		result.Posted = append(result.Posted, NewScheduledPost(c, p))
	}
	return result
}
