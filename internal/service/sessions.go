package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/config"
	"mikao/internal/db"
)

const (
	// SessionMaxAge is when a session ends however much it is used.
	// NIST SP 800-63B-4 recommends 30 days for a login with one factor. The
	// second step does not make it shorter.
	SessionMaxAge = 30 * 24 * time.Hour
	// SessionMaxIdle is when a session ends that is not used.
	SessionMaxIdle = 7 * 24 * time.Hour
	// KnownBrowserMaxAge is how long after a login its browser is known.
	KnownBrowserMaxAge = 90 * 24 * time.Hour

	// useWrittenEvery spares most requests from writing the last use.
	useWrittenEvery = 5 * time.Minute

	// Of these, a user has at most so many. A login beyond that removes
	// the oldest, so that no script can fill the database.
	maxSessions      = 50
	maxKnownBrowsers = 50

	maxUserAgentBytes = 512
)

// Client is where a request came from.
type Client struct {
	Address   netip.Addr
	UserAgent string
}

// userAgent returns what the database can store of the header.
func (c Client) userAgent() string {
	text := c.UserAgent[:min(len(c.UserAgent), maxUserAgentBytes)]
	return strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", "")
}

// Login is who a valid session belongs to.
type Login struct {
	User      User
	SessionID uuid.UUID
}

// Actor returns the logged-in user as an actor.
func (l Login) Actor() Actor { return AsUser(l.User.ID) }

// NewSession is a session that has just begun. Its secrets are for the
// browser and are stored nowhere.
type NewSession struct {
	User  User
	Token config.Secret
	// Browser makes the browser known for later logins. It is empty if
	// the session did not begin with a login.
	Browser config.Secret
	// RecoveryCodesLeft is set if the login took a recovery code.
	RecoveryCodesLeft *int64
}

// Session is one of a user's sessions.
type Session struct {
	ID        uuid.UUID
	CreatedAt time.Time
	// LastUsedAt is a few minutes late. Client is from the same time.
	LastUsedAt time.Time
	Client     Client
}

// StartSession begins a session for the user whom VerifyLogin returned,
// who acts here, and records the login. If the password has been changed
// or the user disabled since, it returns ErrWrongPassword.
//
// code is from the user's app or a recovery code. If they have a second login
// step, nothing begins without a right one: the errors are ErrCodeRequired
// and ErrWrongCode. Otherwise it does not matter.
//
// browser is the secret of an earlier login that the browser still has,
// or empty. The new one replaces it.
func (s *Service) StartSession(ctx context.Context, user User, code config.Secret, client Client, browser config.Secret) (NewSession, error) {
	started := NewSession{Browser: newToken()}
	err := s.change(ctx, AsUser(user.ID), func(op *operation) error {
		now, err := op.visibleUser(ctx, user.ID)
		if err != nil {
			return err
		}
		if now.SessionGeneration != user.SessionGeneration {
			return ErrWrongPassword
		}
		step, err := s.passSecondStep(ctx, op, now, code)
		if err != nil {
			return err
		}
		if step == byRecoveryCode {
			left, err := op.CountRecoveryCodes(ctx, now.ID)
			if err != nil {
				return fmt.Errorf("count the recovery codes: %w", err)
			}
			started.RecoveryCodesLeft = &left
		}
		started.User = newUser(now)
		if started.Token, err = op.startSession(ctx, now, client); err != nil {
			return err
		}
		if err := op.replaceKnownBrowser(ctx, user.ID, browser, started.Browser); err != nil {
			return fmt.Errorf("remember the browser: %w", err)
		}
		return op.record(ctx, ActionUserLogin, &now.ID, now.Name,
			step.addTo(Details{"address": client.Address.String()}))
	})
	if errors.Is(err, ErrNotAllowed) { // Disabled or deleted.
		err = ErrWrongPassword
	}
	if err != nil {
		return NewSession{}, err
	}
	return started, nil
}

// startSession stores a session of the user as they are in this
// transaction, and returns its token.
func (op *operation) startSession(ctx context.Context, user db.User, client Client) (config.Secret, error) {
	err := op.DeleteOldestSessions(ctx, db.DeleteOldestSessionsParams{UserID: user.ID, Kept: maxSessions - 1})
	if err != nil {
		return config.Secret{}, fmt.Errorf("remove old sessions: %w", err)
	}
	// Also after a change of the password, which ends the others.
	op.endsAccess(user.ID)
	token := newToken()
	err = op.CreateSession(ctx, db.CreateSessionParams{
		ID:         uuid.NewV7(),
		UserID:     user.ID,
		TokenHash:  hashToken(token),
		Generation: user.SessionGeneration,
		Address:    client.Address,
		UserAgent:  client.userAgent(),
		MaxIdle:    SessionMaxIdle,
	})
	if err != nil {
		return config.Secret{}, fmt.Errorf("store the session: %w", err)
	}
	return token, nil
}

func (op *operation) replaceKnownBrowser(ctx context.Context, user uuid.UUID, old, token config.Secret) error {
	err := op.DeleteKnownBrowser(ctx, db.DeleteKnownBrowserParams{TokenHash: hashToken(old), UserID: user})
	if err != nil {
		return err
	}
	err = op.DeleteOldestKnownBrowsers(ctx, db.DeleteOldestKnownBrowsersParams{UserID: user, Kept: maxKnownBrowsers - 1})
	if err != nil {
		return err
	}
	return op.AddKnownBrowser(ctx, db.AddKnownBrowserParams{
		TokenHash: hashToken(token), UserID: user, MaxAge: KnownBrowserMaxAge,
	})
}

// Authenticate returns who the session with this token belongs to, and
// notes its use by client. It returns ErrNoSession if there is none, if
// it has expired, or if something has ended the user's sessions.
func (s *Service) Authenticate(ctx context.Context, token config.Secret, client Client) (Login, error) {
	queries := db.New(s.pool)
	row, err := queries.GetSession(ctx, db.GetSessionParams{
		TokenHash: hashToken(token), WrittenEvery: useWrittenEvery,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Login{}, ErrNoSession
	}
	if err != nil {
		return Login{}, fmt.Errorf("read the session: %w", err)
	}
	if row.Stale {
		err := queries.UseSession(ctx, db.UseSessionParams{
			ID:           row.ID,
			Address:      client.Address,
			UserAgent:    client.userAgent(),
			MaxAge:       SessionMaxAge,
			MaxIdle:      SessionMaxIdle,
			WrittenEvery: useWrittenEvery,
		})
		if err != nil {
			return Login{}, fmt.Errorf("note the use of the session: %w", err)
		}
	}
	return Login{User: newUser(row.User), SessionID: row.ID}, nil
}

// ListSessions returns the acting user's valid sessions, the last used
// first.
func (s *Service) ListSessions(ctx context.Context, actor Actor) ([]Session, error) {
	if actor.kind != KindUser {
		return nil, ErrNotAllowed
	}
	sessions := []Session{}
	err := s.read(ctx, actor, func(op *operation) error {
		rows, err := op.ListSessions(ctx, actor.userID)
		if err != nil {
			return fmt.Errorf("list the sessions: %w", err)
		}
		for _, row := range rows {
			sessions = append(sessions, Session{
				ID:         row.ID,
				CreatedAt:  row.CreatedAt,
				LastUsedAt: row.LastUsedAt,
				Client:     Client{Address: row.Address, UserAgent: row.UserAgent},
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

// EndSession ends one of the acting user's sessions. Another user's is
// not found.
func (s *Service) EndSession(ctx context.Context, actor Actor, id uuid.UUID) error {
	if actor.kind != KindUser {
		return ErrNotAllowed
	}
	return s.change(ctx, actor, func(op *operation) error {
		deleted, err := op.DeleteSession(ctx, db.DeleteSessionParams{ID: id, UserID: actor.userID})
		if err != nil {
			return fmt.Errorf("end the session: %w", err)
		}
		if deleted == 0 {
			return ErrNotFound
		}
		op.endsAccess(actor.userID)
		return nil
	})
}

// EndOtherSessions ends all of the acting user's sessions but one.
func (s *Service) EndOtherSessions(ctx context.Context, actor Actor, kept uuid.UUID) error {
	if actor.kind != KindUser {
		return ErrNotAllowed
	}
	return s.change(ctx, actor, func(op *operation) error {
		err := op.DeleteOtherSessions(ctx, db.DeleteOtherSessionsParams{UserID: actor.userID, Kept: kept})
		if err != nil {
			return fmt.Errorf("end the other sessions: %w", err)
		}
		op.endsAccess(actor.userID)
		return nil
	})
}

// IsKnownBrowser reports whether the user with this name has logged in
// with the browser that has this secret from StartSession.
func (s *Service) IsKnownBrowser(ctx context.Context, name string, browser config.Secret) (bool, error) {
	if browser.Reveal() == "" || checkName(name) != nil {
		return false, nil
	}
	known, err := db.New(s.pool).IsKnownBrowser(ctx, db.IsKnownBrowserParams{
		TokenHash: hashToken(browser), Name: name,
	})
	if err != nil {
		return false, fmt.Errorf("look for the browser: %w", err)
	}
	return known, nil
}

// CleanUp removes sessions that have ended, browsers that are no longer
// known, old keys of posted notes, and what is left of scheduled posts some
// time after they were posted or cancelled. Nothing depends on when it runs.
// It has no actor, since nobody misses any of this.
func (s *Service) CleanUp(ctx context.Context) error {
	queries := db.New(s.pool)
	if err := queries.DeleteEndedSessions(ctx); err != nil {
		return fmt.Errorf("remove ended sessions: %w", err)
	}
	if err := queries.DeleteExpiredKnownBrowsers(ctx); err != nil {
		return fmt.Errorf("remove expired browsers: %w", err)
	}
	if err := queries.DeleteOldSubmissions(ctx, submissionsKept); err != nil {
		return fmt.Errorf("remove old keys of notes: %w", err)
	}
	if err := queries.DeleteOldScheduledPosts(ctx, scheduledKept); err != nil {
		return fmt.Errorf("remove old scheduled posts: %w", err)
	}
	return nil
}

func newToken() config.Secret { return config.NewSecret(rand.Text()) }

// hashToken needs neither a salt nor much work, unlike the hash of a
// password: nobody can guess a random token.
func hashToken(token config.Secret) []byte {
	hash := sha256.Sum256([]byte(token.Reveal()))
	return hash[:]
}
