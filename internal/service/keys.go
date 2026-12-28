package service

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"mikao/internal/db"
	"mikao/internal/secret"
)

// The actions on the keys that encrypt access tokens and the secrets of
// second login steps.
const (
	ActionKeyRotate  Action = "encryption_key.rotate"
	ActionKeyAbandon Action = "encryption_key.abandon"
)

// EncryptionKey is a key in the key file, or one that the file lacks but
// something stored is encrypted with.
type EncryptionKey struct {
	ID string
	// Current is the key for new values.
	Current bool
	InFile  bool
	// Connections counts those whose access token is encrypted with it.
	Connections int64
	// Usable leaves out those whose access token Misskey has refused.
	Usable int64
	// TOTPUsers counts the users whose app has a secret that is encrypted
	// with it.
	TOTPUsers int64
	// Apps counts the applications at Mastodon servers whose secret is
	// encrypted with it.
	Apps int64
}

// Needed reports whether something would stop working without the key.
func (k EncryptionKey) Needed() bool { return k.Usable > 0 || k.TOTPUsers > 0 || k.Apps > 0 }

// ErrKeyInFile means that a key cannot be given up, since the key file
// has it.
var ErrKeyInFile = errors.New("the key file has this key")

// MissingKeyError means that access tokens or secrets of second login steps
// are encrypted with keys that the key file lacks.
type MissingKeyError struct{ Keys []EncryptionKey }

func (e *MissingKeyError) Error() string {
	text := "the key file does not fit the database:"
	for i, key := range e.Keys {
		if i > 0 {
			text += ","
		}
		text += fmt.Sprintf(" it lacks the key %s of %d connections", key.ID, key.Usable)
		if key.TOTPUsers > 0 {
			text += fmt.Sprintf(" and the second login step of %d users", key.TOTPUsers)
		}
		if key.Apps > 0 {
			text += fmt.Sprintf(" and of %d applications at Mastodon servers", key.Apps)
		}
	}
	return text
}

// CheckEncryptionKeys returns an error unless the key file can be read
// and decrypts every access token that may still work, and every secret of a
// second login step. It has no actor, since it runs when mikao starts and tells nothing to users.
func (s *Service) CheckEncryptionKeys(ctx context.Context) error {
	keys, err := s.encryptionKeys(ctx, db.New(s.pool))
	if err != nil {
		return err
	}
	missing := slices.DeleteFunc(keys, func(key EncryptionKey) bool { return key.InFile || !key.Needed() })
	if len(missing) > 0 {
		return &MissingKeyError{missing}
	}
	return nil
}

// ListEncryptionKeys returns the keys in the key file in its order, and
// then those it lacks. Only the command line may.
func (s *Service) ListEncryptionKeys(ctx context.Context, actor Actor) (keys []EncryptionKey, err error) {
	if actor.kind != KindCommandLine {
		return nil, ErrNotAllowed
	}
	err = s.read(ctx, actor, func(op *operation) error {
		keys, err = s.encryptionKeys(ctx, op.Queries)
		return err
	})
	return keys, err
}

func (s *Service) encryptionKeys(ctx context.Context, queries *db.Queries) ([]EncryptionKey, error) {
	ids, err := s.keys.KeyIDs()
	if err != nil {
		return nil, err
	}
	counts, err := queries.CountEncryptionKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("count the encryption keys: %w", err)
	}
	var keys []EncryptionKey
	for i, id := range ids {
		keys = append(keys, EncryptionKey{ID: id, Current: i == 0, InFile: true})
	}
	for _, count := range counts {
		i := slices.Index(ids, count.EncryptionKeyID)
		if i < 0 {
			i = len(keys)
			keys = append(keys, EncryptionKey{ID: count.EncryptionKeyID})
		}
		keys[i].Connections, keys[i].Usable = count.Connections, count.Usable
		keys[i].TOTPUsers, keys[i].Apps = count.TotpUsers, count.Apps
	}
	return keys, nil
}

// RotateEncryptionKeys encrypts every access token and every secret of a
// second login step with the current key, and returns the keys as they are used afterwards. What it cannot
// decrypt, because the key file lacks the key, stays as it is.
func (s *Service) RotateEncryptionKeys(ctx context.Context, actor Actor) (keys []EncryptionKey, err error) {
	if actor.kind != KindCommandLine {
		return nil, ErrNotAllowed
	}
	err = s.change(ctx, actor, func(op *operation) error {
		ids, err := s.keys.KeyIDs()
		if err != nil {
			return err
		}
		current := ids[0]
		rows, err := op.ListConnectionsToEncrypt(ctx, current)
		if err != nil {
			return fmt.Errorf("read the encrypted keys: %w", err)
		}
		connections := 0
		for _, row := range rows {
			value, ok, err := s.encryptAnew(secret.Value{KeyID: row.EncryptionKeyID, Data: row.EncryptedKey}, row.ID[:])
			if err != nil {
				return fmt.Errorf("connection %s: %w", row.ID, err)
			}
			if !ok {
				continue
			}
			err = op.EncryptConnection(ctx, db.EncryptConnectionParams{
				ID: row.ID, EncryptedKey: value.Data, EncryptionKeyID: value.KeyID,
			})
			if err != nil {
				return connectionWriteError(err)
			}
			connections++
		}
		users, err := s.rotateTOTPSecrets(ctx, op, current)
		if err != nil {
			return err
		}
		apps, err := s.rotateOAuth(ctx, op, current)
		if err != nil {
			return err
		}
		if connections > 0 || users > 0 || apps > 0 {
			err := op.record(ctx, ActionKeyRotate, nil, current, encryptedDetails(int64(connections), int64(users), int64(apps)))
			if err != nil {
				return err
			}
		}
		keys, err = s.encryptionKeys(ctx, op.Queries)
		return err
	})
	return keys, err
}

// rotateTOTPSecrets returns how many it has encrypted with the current key.
func (s *Service) rotateTOTPSecrets(ctx context.Context, op *operation, current string) (users int, err error) {
	rows, err := op.ListTOTPSecretsToEncrypt(ctx, current)
	if err != nil {
		return 0, fmt.Errorf("read the secrets of second steps: %w", err)
	}
	for _, row := range rows {
		value, ok, err := s.encryptAnew(secret.Value{KeyID: row.EncryptionKeyID, Data: row.EncryptedSecret}, totpPlace(row.UserID))
		if err != nil {
			return 0, fmt.Errorf("secret of the second step of %s: %w", row.UserID, err)
		}
		if !ok {
			continue
		}
		err = op.EncryptTOTPSecret(ctx, db.EncryptTOTPSecretParams{
			UserID: row.UserID, EncryptedSecret: value.Data, EncryptionKeyID: value.KeyID,
		})
		if err != nil {
			return 0, fmt.Errorf("store the secret of a second step: %w", err)
		}
		users++
	}
	return users, nil
}

// rotateOAuth encrypts the secrets of applications and what belongs to
// approvals that are not completed with the current key. It returns the
// number of the former.
func (s *Service) rotateOAuth(ctx context.Context, op *operation, current string) (apps int, err error) {
	rows, err := op.ListOAuthAppsToEncrypt(ctx, current)
	if err != nil {
		return 0, fmt.Errorf("read the secrets of applications: %w", err)
	}
	for _, row := range rows {
		value, ok, err := s.encryptAnew(secret.Value{KeyID: row.EncryptionKeyID, Data: row.EncryptedSecret}, oauthAppPlace(row.ID))
		if err != nil {
			return 0, fmt.Errorf("secret of the application %s: %w", row.ID, err)
		}
		if !ok {
			continue
		}
		err = op.EncryptOAuthApp(ctx, db.EncryptOAuthAppParams{ID: row.ID, EncryptedSecret: value.Data, EncryptionKeyID: value.KeyID})
		if err != nil {
			return 0, fmt.Errorf("store the secret of an application: %w", err)
		}
		apps++
	}
	pending, err := op.ListOAuthApprovalsToEncrypt(ctx, current)
	if err != nil {
		return 0, fmt.Errorf("read the approvals: %w", err)
	}
	for _, row := range pending {
		value, ok, err := s.encryptAnew(secret.Value{KeyID: row.EncryptionKeyID, Data: row.EncryptedVerifier}, oauthApprovalPlace(row.StateHash))
		if err != nil {
			return 0, fmt.Errorf("an approval: %w", err)
		}
		if !ok {
			continue
		}
		err = op.EncryptOAuthApproval(ctx, db.EncryptOAuthApprovalParams{
			StateHash: row.StateHash, EncryptedVerifier: value.Data, EncryptionKeyID: value.KeyID,
		})
		if err != nil {
			return 0, fmt.Errorf("store an approval: %w", err)
		}
	}
	return apps, nil
}

// encryptAnew encrypts a value with the current key. It reports false if
// the key file lacks the key that the value has.
func (s *Service) encryptAnew(value secret.Value, bound []byte) (secret.Value, bool, error) {
	plain, err := s.keys.Decrypt(value, bound)
	var unknown *secret.UnknownKeyError
	if errors.As(err, &unknown) {
		return secret.Value{}, false, nil
	}
	if err != nil {
		return secret.Value{}, false, err
	}
	value, err = s.keys.Encrypt(plain, bound)
	return value, err == nil, err
}

// encryptedDetails says in the audit log how much a change of the keys was
// about.
func encryptedDetails(connections, totpUsers, apps int64) Details {
	details := Details{"connections": fmt.Sprint(connections)}
	if totpUsers > 0 {
		details["totp_users"] = fmt.Sprint(totpUsers)
	}
	if apps > 0 {
		details["applications"] = fmt.Sprint(apps)
	}
	return details
}

// Abandoned is what was lost with an encryption key.
type Abandoned struct {
	// Connections counts those that need a new access token.
	Connections int64
	// TOTPUsers counts the users whose app does not work any more.
	TOTPUsers int64
	// Apps counts the applications at Mastodon servers that mikao has
	// forgotten. It registers new ones when they are needed.
	Apps int64
}

// AbandonEncryptionKey gives up a key that is lost. The connections that
// need it become invalid until their owners supply new access tokens.
//
// Users whose second login step needs it still have one, or whoever knows
// their password would be let in. They get in with a recovery code, or once
// an administrator or the command line has turned the step off.
//
// Applications at Mastodon servers are forgotten. mikao cannot revoke the
// tokens any more that they got.
func (s *Service) AbandonEncryptionKey(ctx context.Context, actor Actor, id string) (lost Abandoned, err error) {
	if actor.kind != KindCommandLine {
		return Abandoned{}, ErrNotAllowed
	}
	err = s.change(ctx, actor, func(op *operation) error {
		keys, err := s.encryptionKeys(ctx, op.Queries)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(keys, func(key EncryptionKey) bool { return key.ID == id })
		switch {
		case i < 0:
			return ErrNotFound
		case keys[i].InFile:
			return ErrKeyInFile
		}
		if lost.Connections, err = op.AbandonEncryptionKey(ctx, id); err != nil {
			return connectionWriteError(err)
		}
		if lost.TOTPUsers, err = op.AbandonTOTPSecrets(ctx, id); err != nil {
			return fmt.Errorf("give up the secrets of second steps: %w", err)
		}
		if err := op.AbandonOAuthApprovals(ctx, id); err != nil {
			return fmt.Errorf("give up approvals: %w", err)
		}
		if lost.Apps, err = op.AbandonOAuthApps(ctx, id); err != nil {
			return fmt.Errorf("give up applications: %w", err)
		}
		if lost == (Abandoned{}) {
			return nil
		}
		if lost.Connections > 0 {
			op.endsAccess(everybody)
		}
		return op.record(ctx, ActionKeyAbandon, nil, id, encryptedDetails(lost.Connections, lost.TOTPUsers, lost.Apps))
	})
	return lost, err
}
