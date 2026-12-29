package service

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/db"
)

// Action is what an entry of the audit log says was done. The part
// before the dot is the kind of its subject.
type Action string

// The actions on users.
const (
	ActionUserLogin          Action = "user.login"
	ActionUserCreate         Action = "user.create"
	ActionUserRename         Action = "user.rename"
	ActionUserDisable        Action = "user.disable"
	ActionUserEnable         Action = "user.enable"
	ActionUserDelete         Action = "user.delete"
	ActionUserChangeRole     Action = "user.change_role"
	ActionUserResetPassword  Action = "user.reset_password"
	ActionUserChangePassword Action = "user.change_password"

	ActionUserEnableTOTP         Action = "user.enable_totp"
	ActionUserDisableTOTP        Action = "user.disable_totp"
	ActionUserRenewRecoveryCodes Action = "user.renew_recovery_codes"

	// Recorded only for the command line, like what changes a connection's
	// posts.
	ActionUserSaveAccountSet   Action = "user.save_account_set"
	ActionUserDeleteAccountSet Action = "user.delete_account_set"
)

// The actions on connections. ActionConnectionCheck and those that read or
// change something on the server are recorded only for the command line.
const (
	ActionConnectionCreate     Action = "connection.create"
	ActionConnectionReplaceKey Action = "connection.replace_key"
	ActionConnectionCheck      Action = "connection.check"
	ActionConnectionDisable    Action = "connection.disable"
	ActionConnectionEnable     Action = "connection.enable"
	ActionConnectionRemove     Action = "connection.remove"

	ActionConnectionReadTimeline Action = "connection.read_timeline"
	ActionConnectionReadNote     Action = "connection.read_note"

	ActionConnectionReadProfile         Action = "connection.read_profile"
	ActionConnectionFollow              Action = "connection.follow"
	ActionConnectionUnfollow            Action = "connection.unfollow"
	ActionConnectionCancelFollowRequest Action = "connection.cancel_follow_request"
	ActionConnectionReadFollowRequests  Action = "connection.read_follow_requests"
	ActionConnectionAcceptFollowRequest Action = "connection.accept_follow_request"
	ActionConnectionRejectFollowRequest Action = "connection.reject_follow_request"

	ActionConnectionReadNotifications     Action = "connection.read_notifications"
	ActionConnectionMarkNotificationsRead Action = "connection.mark_notifications_read"

	ActionConnectionReadEmojis Action = "connection.read_emojis"
	ActionConnectionPost       Action = "connection.post"
	ActionConnectionRenote     Action = "connection.renote"
	ActionConnectionDeleteNote Action = "connection.delete_note"
	ActionConnectionReact      Action = "connection.react"
	ActionConnectionUnreact    Action = "connection.unreact"
	ActionConnectionVote       Action = "connection.vote"
	ActionConnectionUpload     Action = "connection.upload"

	ActionConnectionSchedule         Action = "connection.schedule"
	ActionConnectionReadScheduled    Action = "connection.read_scheduled"
	ActionConnectionEditScheduled    Action = "connection.edit_scheduled"
	ActionConnectionCancelScheduled  Action = "connection.cancel_scheduled"
	ActionConnectionRetryScheduled   Action = "connection.retry_scheduled"
	ActionConnectionResolveScheduled Action = "connection.resolve_scheduled"
)

// ActionSettingChange is recorded with the old and the new value, also
// when a setting gets its default back.
const ActionSettingChange Action = "setting.change"

// Details are the particulars of an audit entry, such as the old and the
// new role. They must not hold secrets or the text of notes.
type Details map[string]string

// record adds an entry to the audit log. subjectID is nil for a kind of
// subject that has no ids.
func (op *operation) record(ctx context.Context, action Action, subjectID *uuid.UUID, subjectName string, details Details) error {
	if details == nil {
		details = Details{}
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("write the audit log: %w", err)
	}
	entry := db.AddAuditEntryParams{
		ID:          uuid.NewV7(),
		ActorKind:   string(op.actor.kind),
		ActorName:   op.name,
		Action:      string(action),
		SubjectID:   subjectID,
		SubjectName: subjectName,
		Details:     encoded,
	}
	if op.actor.kind == KindUser {
		entry.ActorID = &op.actor.userID
	}
	if err := op.AddAuditEntry(ctx, entry); err != nil {
		return fmt.Errorf("write the audit log: %w", err)
	}
	return nil
}

// AuditEntry says who did what to whom, with the names as they were
// then. The actor and the subject may have been deleted since.
type AuditEntry struct {
	ID        uuid.UUID
	At        time.Time
	ActorKind ActorKind
	// ActorID is nil unless ActorKind is KindUser.
	ActorID *uuid.UUID
	// ActorName is the operating system user for KindCommandLine.
	ActorName string
	Action    Action
	// SubjectID is nil for a kind of subject that has no ids.
	SubjectID   *uuid.UUID
	SubjectName string
	Details     Details
}

// ListAudit returns the audit log, the newest entries first. Only
// superadmins may read it.
func (s *Service) ListAudit(ctx context.Context, actor Actor, request PageRequest) (Page[AuditEntry], error) {
	rows, err := request.rows()
	if err != nil {
		return Page[AuditEntry]{}, err
	}
	var before *uuid.UUID
	if request.After != "" {
		id, err := uuid.Parse(request.After)
		if err != nil {
			return Page[AuditEntry]{}, errAfter
		}
		before = &id
	}
	var entries []db.AuditLog
	err = s.read(ctx, actor, func(op *operation) error {
		if !op.allowed(authz.ReadAudit, "") {
			return ErrNotAllowed
		}
		entries, err = op.ListAuditEntries(ctx, db.ListAuditEntriesParams{Before: before, MaxRows: rows})
		if err != nil {
			return fmt.Errorf("read the audit log: %w", err)
		}
		return nil
	})
	if err != nil {
		return Page[AuditEntry]{}, err
	}
	return newPage(entries, rows, newAuditEntry,
		func(row db.AuditLog) string { return row.ID.String() })
}

func newAuditEntry(row db.AuditLog) (AuditEntry, error) {
	entry := AuditEntry{
		ID:          row.ID,
		At:          row.At,
		ActorKind:   ActorKind(row.ActorKind),
		ActorID:     row.ActorID,
		ActorName:   row.ActorName,
		Action:      Action(row.Action),
		SubjectID:   row.SubjectID,
		SubjectName: row.SubjectName,
	}
	if err := json.Unmarshal(row.Details, &entry.Details); err != nil {
		return AuditEntry{}, fmt.Errorf("read the audit log: %w", err)
	}
	return entry, nil
}
