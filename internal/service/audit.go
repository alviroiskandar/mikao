package service

import (
	"context"
	"encoding/json"
	"fmt"
	"uuid"

	"mikao/internal/db"
)

// Action is what an entry of the audit log says was done. The part
// before the dot is the kind of its subject.
type Action string

// The actions on users.
const (
	ActionUserCreate         Action = "user.create"
	ActionUserRename         Action = "user.rename"
	ActionUserDisable        Action = "user.disable"
	ActionUserEnable         Action = "user.enable"
	ActionUserDelete         Action = "user.delete"
	ActionUserChangeRole     Action = "user.change_role"
	ActionUserResetPassword  Action = "user.reset_password"
	ActionUserChangePassword Action = "user.change_password"
)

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
