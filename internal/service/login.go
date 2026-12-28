package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"mikao/internal/config"
	"mikao/internal/db"
)

// maxVerifiedBytes keeps strangers from occupying the server with huge
// passwords. It is above maxPasswordBytes, since a password may come in
// a longer encoding than the one it was set in.
const maxVerifiedBytes = 4 * maxPasswordBytes

// VerifyLogin returns the user with this name and password. If there is
// no such user, if they are disabled, or if the password is wrong, it
// returns ErrWrongPassword, always after the same work.
//
// It records nothing: the login happens when the caller passes the user
// to StartSession, which refuses if the password was changed in between, and
// asks for a code if the user has a second login step. The caller also limits
// how often strangers can try.
func (s *Service) VerifyLogin(ctx context.Context, name string, password config.Secret) (User, error) {
	if len(password.Reveal()) > maxVerifiedBytes {
		return User{}, ErrWrongPassword
	}
	queries := db.New(s.pool)
	var user db.User
	found := false
	if checkName(name) == nil { // Others may be more than a query can take.
		var err error
		user, err = queries.GetUserByName(ctx, name)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return User{}, fmt.Errorf("read the user: %w", err)
		}
		found = err == nil
	}
	hash := s.passwords.Decoy()
	if found {
		hash = user.PasswordHash
	}
	ok, err := s.passwords.Verify(ctx, hash, password)
	if err != nil {
		return User{}, fmt.Errorf("verify the password: %w", err)
	}
	if !ok || !found || user.Disabled {
		return User{}, ErrWrongPassword
	}

	if s.passwords.Outdated(hash) {
		upgraded, err := s.passwords.Hash(ctx, password)
		if err != nil {
			return User{}, fmt.Errorf("hash the password: %w", err)
		}
		err = queries.UpgradePasswordHash(ctx, db.UpgradePasswordHashParams{
			ID: user.ID, OldHash: hash, NewHash: upgraded,
		})
		if err != nil {
			return User{}, writeError(err)
		}
	}
	return newUser(user), nil
}

// verifyOwnPassword returns the acting user if this is their password. The
// operation that relies on it begins with stillVerified.
func (s *Service) verifyOwnPassword(ctx context.Context, actor Actor, password config.Secret) (db.User, error) {
	if actor.kind != KindUser {
		return db.User{}, ErrNotAllowed
	}
	if len(password.Reveal()) > maxVerifiedBytes {
		return db.User{}, ErrWrongPassword
	}
	var user db.User
	err := s.read(ctx, actor, func(op *operation) (err error) {
		user, err = op.visibleUser(ctx, actor.userID)
		return err
	})
	if err != nil {
		return db.User{}, err
	}
	ok, err := s.passwords.Verify(ctx, user.PasswordHash, password)
	if err != nil {
		return db.User{}, fmt.Errorf("verify the password: %w", err)
	}
	if !ok {
		return db.User{}, ErrWrongPassword
	}
	return user, nil
}

// stillVerified returns the user whom verifyOwnPassword returned as they
// are now, and keeps others from changing them. The password may have been
// reset since it was verified. The hash alone does not tell, since a login
// may upgrade it.
func (op *operation) stillVerified(ctx context.Context, before db.User) (db.User, error) {
	user, err := op.GetUserForUpdate(ctx, before.ID)
	if err := op.checkVisible(user, err); err != nil {
		return db.User{}, err
	}
	if user.SessionGeneration != before.SessionGeneration {
		return db.User{}, ErrWrongPassword
	}
	return user, nil
}

// ChangeOwnPassword changes the password of the acting user, who must
// know the current one and pass the second login step if they have one, and
// ends their sessions. The session it returns takes the place of the one in
// use.
func (s *Service) ChangeOwnPassword(ctx context.Context, actor Actor, proof Proof, password config.Secret, client Client) (NewSession, error) {
	before, err := s.verifyOwnPassword(ctx, actor, proof.Password)
	if err != nil {
		return NewSession{}, err
	}
	hash, err := s.hashNew(ctx, password)
	if err != nil {
		return NewSession{}, err
	}

	var started NewSession
	err = s.changeUsers(ctx, actor, func(op *operation) error {
		user, err := op.stillVerified(ctx, before)
		if err != nil {
			return err
		}
		step, err := s.passSecondStep(ctx, op, user, proof.Code)
		if err != nil {
			return err
		}
		user, err = op.ChangeUserPassword(ctx, db.ChangeUserPasswordParams{ID: user.ID, PasswordHash: hash})
		if err != nil {
			return writeError(err)
		}
		started.User = newUser(user)
		if started.Token, err = op.startSession(ctx, user, client); err != nil {
			return err
		}
		return op.record(ctx, ActionUserChangePassword, &user.ID, user.Name, step.addTo(Details{}))
	})
	if err != nil {
		return NewSession{}, err
	}
	return started, nil
}
