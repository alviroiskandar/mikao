package service

import (
	"slices"

	"mikao/internal/misskey"
)

// Abilities say what mikao can do with the accounts on a server. Pages and
// commands go by this, and never ask what a server runs.
type Abilities struct {
	// Timelines are those that the server has, in the order to show them in.
	Timelines []TimelineName `json:"timelines"`
	// Write is posting, now or later, reacting, voting and deleting.
	Write bool `json:"write"`
	// Follow is following users and answering requests to follow the account.
	Follow bool `json:"follow"`
	// Reactions means that one can react with any emoji, and not only with a
	// heart, which is a favourite.
	Reactions bool `json:"reactions"`
	// NamesRecipients means that a note reaches those whom its text names, and
	// that a reply tells nobody else of itself. mikao writes the names of
	// Post.RecipientIDs in front of the text then, whatever the visibility is.
	NamesRecipients bool `json:"namesRecipients"`
	// VotesTogether means that one votes once in a poll, for all that one
	// chooses, and not in one's own.
	VotesTogether bool `json:"votesTogether"`
	// SensitiveNotes means that a note is marked as sensitive with all its
	// files; see Post.Sensitive. Elsewhere, each file has a mark.
	SensitiveNotes bool `json:"sensitiveNotes"`
	// KeepsFiles means that a file stays on the server if no note has it.
	KeepsFiles bool `json:"keepsFiles"`
	// Markup means that the server shows Misskey's markup as what it stands for.
	Markup        bool `json:"markup"`
	Notifications bool `json:"notifications"`
	// FollowsMoved means that one can also follow a user who has moved to
	// another account.
	FollowsMoved bool `json:"followsMoved"`
	// Live means that an open page is told what happens.
	Live bool `json:"live"`
	// TellsAll means that a stream also tells of reactions, renotes and votes,
	// and of what was read elsewhere. Without it, mikao asks for these from time
	// to time.
	TellsAll bool `json:"tellsAll"`
	// ShowsOnline means that others can see the account as online while there is
	// a stream.
	ShowsOnline bool `json:"showsOnline"`
	// PhotosByName means that the server has the photo of a user under
	// /avatar/@name@host. Elsewhere, Service.UserPhotos finds it.
	PhotosByName bool `json:"photosByName"`
	// HomeEnds means that the server keeps only the newest part of a home
	// timeline.
	HomeEnds bool `json:"homeEnds"`
	// Words says whose words the users of the server know.
	Words Words `json:"words"`
}

// Words names a set of words for the same things.
type Words string

// The sets.
const (
	WordsNotes Words = "notes" // notes, renotes and reactions
	WordsPosts Words = "posts" // posts, boosts and favourites
)

// Values returns the sets as text, for the TypeScript of the pages.
func (Words) Values() []string { return []string{string(WordsNotes), string(WordsPosts)} }

// Abilities returns what mikao can do with the account.
func (c Connection) Abilities() Abilities { return c.Software.abilities() }

func (s Software) abilities() Abilities {
	if s == SoftwareMastodon {
		return Abilities{
			Timelines: []TimelineName{TimelineHome, TimelineLocal, TimelineGlobal}, Write: true, Follow: true, Notifications: true, Live: true, HomeEnds: true,
			NamesRecipients: true, VotesTogether: true, SensitiveNotes: true, Words: WordsPosts,
		}
	}
	return Abilities{
		Timelines: Timelines, Write: true, Follow: true, Notifications: true, FollowsMoved: true, Live: true, TellsAll: true, ShowsOnline: true,
		Reactions: true, KeepsFiles: true, Markup: true, PhotosByName: true, Words: WordsNotes,
	}
}

// What the actions on connections need. One that is in no list needs Write, so
// nothing new is possible by mistake where mikao only reads.
var (
	toRead = []Action{
		ActionConnectionCheck, ActionConnectionReadTimeline, ActionConnectionReadNote, ActionConnectionReadProfile,
	}
	toFollow = []Action{
		ActionConnectionFollow, ActionConnectionUnfollow, ActionConnectionCancelFollowRequest,
		ActionConnectionReadFollowRequests, ActionConnectionAcceptFollowRequest, ActionConnectionRejectFollowRequest,
	}
	toBeNotified = []Action{ActionConnectionReadNotifications, ActionConnectionMarkNotificationsRead}
)

// permissionFor has the permissions that actions take beyond read:account.
var permissionFor = map[Action]misskey.Permission{
	ActionConnectionPost:                  "write:notes",
	ActionConnectionRenote:                "write:notes",
	ActionConnectionDeleteNote:            "write:notes",
	ActionConnectionSchedule:              "write:notes",
	ActionConnectionEditScheduled:         "write:notes",
	ActionConnectionRetryScheduled:        "write:notes",
	ActionConnectionReact:                 "write:reactions",
	ActionConnectionUnreact:               "write:reactions",
	ActionConnectionVote:                  "write:votes",
	ActionConnectionUpload:                "write:drive",
	ActionConnectionReadNotifications:     "read:notifications",
	ActionConnectionMarkNotificationsRead: "write:notifications",
	ActionConnectionFollow:                "write:following",
	ActionConnectionUnfollow:              "write:following",
	ActionConnectionCancelFollowRequest:   "write:following",
	ActionConnectionAcceptFollowRequest:   "write:following",
	ActionConnectionRejectFollowRequest:   "write:following",
}

// approved returns ErrApprovalNeeded if the key of the connection is known not
// to allow an action.
func (c Connection) approved(action Action) error {
	if permission, ok := permissionFor[action]; ok && slices.Contains(c.Lacks(), permission) {
		return ErrApprovalNeeded
	}
	return nil
}

// allow returns ErrNotSupported if mikao cannot do something with the accounts
// on a server.
func (can Abilities) allow(action Action) error {
	able := can.Write
	switch {
	case slices.Contains(toRead, action):
		able = true
	case slices.Contains(toFollow, action):
		able = can.Follow
	case slices.Contains(toBeNotified, action):
		able = can.Notifications
	}
	if !able {
		return ErrNotSupported
	}
	return nil
}
