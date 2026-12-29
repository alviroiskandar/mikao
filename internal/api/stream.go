package api

import (
	"mikao/internal/service"
)

// StreamMessageType says what a StreamMessage is about.
type StreamMessageType string

// The types, with the fields that they have.
const (
	// StreamLive: from now on, all new notes of Timeline are sent, or all
	// notifications if that is null. What came before has to be asked for.
	StreamLive StreamMessageType = "live"
	// StreamDown: mikao has lost its connection to the server. It says
	// StreamLive again for all that it sends again.
	StreamDown StreamMessageType = "down"
	// StreamNote: Timeline has the new Note.
	StreamNote StreamMessageType = "note"
	// StreamChanged: the note NoteID is now like Note, or gone if that is
	// null.
	StreamChanged StreamMessageType = "changed"
	// StreamNotification: there is a new Notification.
	StreamNotification StreamMessageType = "notification"
	// StreamUnread: so many notifications are Unread, and FollowRequests
	// tells whether somebody asks to follow the account.
	StreamUnread StreamMessageType = "unread"
	// StreamAlive: nothing has happened. A browser cannot see pings.
	StreamAlive StreamMessageType = "alive"
)

// Values returns the types as text, for the TypeScript of the pages.
func (StreamMessageType) Values() []string {
	return []string{
		string(StreamLive), string(StreamDown), string(StreamNote), string(StreamChanged),
		string(StreamNotification), string(StreamUnread), string(StreamAlive),
	}
}

// StreamMessage is what an open page is told.
type StreamMessage struct {
	Type           StreamMessageType     `json:"type"`
	Timeline       *service.TimelineName `json:"timeline"`
	NoteID         *string               `json:"noteId"`
	Note           *Note                 `json:"note"`
	Notification   *Notification         `json:"notification"`
	Unread         *int                  `json:"unread"`
	FollowRequests *bool                 `json:"followRequests"`
}

// StreamRequest is what an open page wants to be told of.
type StreamRequest struct {
	// Timelines are those that it shows.
	Timelines []service.TimelineName `json:"timelines"`
	// Timeline is one more. Pages that were loaded before mikao knew
	// Timelines have only this.
	Timeline *service.TimelineName `json:"timeline,omitempty"`
	// Watch has the ids of notes that it shows since the last time, and
	// Unwatch of those that it does not show any more.
	Watch   []string `json:"watch"`
	Unwatch []string `json:"unwatch"`
}

// NewStreamMessage presents an event of a stream.
func NewStreamMessage(e service.StreamEvent) StreamMessage {
	m := StreamMessage{NoteID: optional(e.NoteID)}
	if e.Timeline != "" {
		m.Timeline = &e.Timeline
	}
	if e.Note != nil {
		note := NewNote(*e.Note)
		m.Note = &note
	}
	switch e.Kind {
	case service.StreamLive:
		m.Type = StreamLive
	case service.StreamDown:
		m.Type = StreamDown
	case service.StreamNote:
		m.Type = StreamNote
	case service.StreamNoteChanged, service.StreamNoteDeleted:
		m.Type = StreamChanged
	case service.StreamNotification:
		m.Type = StreamNotification
		n := NewNotification(*e.Notification)
		m.Notification = &n
	case service.StreamUnread:
		m.Type, m.Unread, m.FollowRequests = StreamUnread, &e.Unread, &e.FollowRequests
	}
	return m
}
