package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/mastodon"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/secret"
)

// How accounts on Mastodon servers are connected; docs/design section 4 says
// why it is done like this.

const (
	// oauthMaxAge leaves time to log in to Mastodon first. The code that
	// follows is good for ten minutes.
	oauthMaxAge = 30 * time.Minute
	// maxOAuthApprovals is how many a user can have at once. Another one
	// replaces the oldest.
	maxOAuthApprovals = 10
	// outOfBand has the server show the code, for whoever has no page to
	// which it could send the browser.
	outOfBand = "urn:ietf:wg:oauth:2.0:oob"
	// oauthAppParameter is added to the callback and names the application.
	oauthAppParameter = "app"
)

// While somebody gets or gives up a token of a user on a server, nobody else
// does. The reservation outlasts all that they may do meanwhile, and ends by
// itself if they do not.
const (
	oauthReserved = 3 * time.Minute
	oauthWork     = 90 * time.Second // and some time afterwards, see detached
	oauthWait     = 15 * time.Second
	oauthPause    = 50 * time.Millisecond
)

// reserveOAuth waits until nobody else gets or gives up a token of a user on
// a server. The caller must call release, and be done with the context that
// it returns.
func (s *Service) reserveOAuth(ctx context.Context, ownerID uuid.UUID, origin string) (working context.Context, release func(), err error) {
	queries, claim := db.New(s.pool), uuid.New()
	for waited := time.Now(); ; {
		n, err := queries.ReserveOAuth(ctx, db.ReserveOAuthParams{OwnerID: ownerID, Origin: origin, Claim: claim, Lasting: oauthReserved})
		if err != nil {
			return nil, nil, fmt.Errorf("reserve the tokens of a user: %w", err)
		}
		if n > 0 {
			break
		}
		if time.Since(waited) > oauthWait {
			return nil, nil, fmt.Errorf("another account of the user is being connected or removed: %w", misskey.ErrBusy)
		}
		if err := sleep(ctx, oauthPause); err != nil {
			return nil, nil, err
		}
	}
	working, cancel := context.WithTimeout(ctx, oauthWork)
	return working, func() {
		cancel()
		ending, cancel := detached(ctx)
		defer cancel()
		// If this fails, others wait until it has expired.
		_ = queries.EndOAuthReservation(ending, db.EndOAuthReservationParams{OwnerID: ownerID, Origin: origin, Claim: claim})
	}, nil
}

// The places to which what is stored encrypted is bound. They differ from
// those of all else, or one could be passed off as the other.
func oauthAppPlace(id uuid.UUID) []byte { return append([]byte("oauth application "), id[:]...) }

func oauthApprovalPlace(stateHash []byte) []byte {
	return append([]byte("oauth approval "), stateHash...)
}

func hashOAuthState(state string) []byte {
	hash := sha256.Sum256([]byte(state))
	return hash[:]
}

func (s *Service) openApp(app db.OauthApp) (mastodon.App, error) {
	plain, err := s.keys.Decrypt(secret.Value{KeyID: app.EncryptionKeyID, Data: app.EncryptedSecret}, oauthAppPlace(app.ID))
	if err != nil {
		return mastodon.App{}, fmt.Errorf("decrypt the secret of an application: %w", err)
	}
	return mastodon.App{ClientID: app.ClientID, Secret: mastodon.NewSecret(string(plain))}, nil
}

// redirectURI is where a server sends the browser back for an application.
// It is another one for each, so that what comes back tells which server
// it comes from.
func redirectURI(app db.OauthApp) string {
	if app.Callback == outOfBand {
		return app.Callback
	}
	return app.Callback + "?" + oauthAppParameter + "=" + app.ID.String()
}

// ensureApp returns the application of an owner at a server, and registers
// it if there is none that the server knows. The caller must hold the
// reservation.
func (s *Service) ensureApp(ctx context.Context, actor Actor, ownerID uuid.UUID, origin netguard.Origin, callback string) (db.OauthApp, mastodon.App, error) {
	none := func(err error) (db.OauthApp, mastodon.App, error) { return db.OauthApp{}, mastodon.App{}, err }
	queries, client := db.New(s.pool), s.mastodonClient(ownerID, origin, misskey.Key{})
	scopes := strings.Join(mastodonScopes, " ")
	row, err := queries.FindOAuthApp(ctx, db.FindOAuthAppParams{
		OwnerID: ownerID, Origin: origin.String(), Callback: callback, Scopes: scopes,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return none(fmt.Errorf("find the application: %w", err))
	}
	if err == nil {
		app, err := s.openApp(row)
		if err != nil {
			return none(err)
		}
		known, err := client.KnowsApp(ctx, app)
		if err != nil {
			return none(fromMastodon(err))
		}
		if known {
			return row, app, nil
		}
		// Its tokens are gone with it.
		if err := queries.DeleteOAuthApp(ctx, row.ID); err != nil {
			return none(fmt.Errorf("delete an application that the server does not know: %w", err))
		}
	}

	row = db.OauthApp{ID: uuid.NewV7(), Callback: callback}
	app, err := client.RegisterApp(ctx, mastodon.NewApp{Name: "mikao", RedirectURI: redirectURI(row), Scopes: mastodonScopes})
	if err != nil {
		return none(fromMastodon(err))
	}
	encrypted, err := s.keys.Encrypt([]byte(app.Secret.Reveal()), oauthAppPlace(row.ID))
	if err != nil {
		return none(fmt.Errorf("encrypt the secret of an application: %w", err))
	}
	err = s.change(ctx, actor, func(op *operation) error {
		if _, err := op.owner(ctx, ownerID, op.GetUserForShare); err != nil {
			return err
		}
		row, err = op.CreateOAuthApp(ctx, db.CreateOAuthAppParams{
			ID: row.ID, OwnerID: ownerID, Origin: origin.String(), Callback: callback, Scopes: scopes,
			ClientID: app.ClientID, EncryptedSecret: encrypted.Data, EncryptionKeyID: encrypted.KeyID,
		})
		if err != nil {
			return fmt.Errorf("store the application: %w", err)
		}
		return nil
	})
	if err != nil {
		return none(err)
	}
	return row, app, nil
}

// prepareApproval says what to ask a user of a server to approve.
func (s *Service) prepareApproval(ctx context.Context, actor Actor, ownerID uuid.UUID, origin netguard.Origin, callback string) (db.OauthApp, mastodon.Approval, error) {
	ctx, release, err := s.reserveOAuth(ctx, ownerID, origin.String())
	if err != nil {
		return db.OauthApp{}, mastodon.Approval{}, err
	}
	defer release()
	row, app, err := s.ensureApp(ctx, actor, ownerID, origin, callback)
	return row, mastodon.Approval{
		App: app, RedirectURI: redirectURI(row), Scopes: mastodonScopes,
		State: mastodon.RandomSecret(), Verifier: mastodon.RandomSecret(),
	}, err
}

// beginOAuth prepares an approval in a browser and returns the URL of the
// server's page for it. connection is the one to get the token, or nil.
func (s *Service) beginOAuth(ctx context.Context, actor Actor, origin netguard.Origin, connection *uuid.UUID, callback string) (string, error) {
	app, approval, err := s.prepareApproval(ctx, actor, actor.userID, origin, callback)
	if err != nil {
		return "", err
	}
	stateHash := hashOAuthState(approval.State.Reveal())
	verifier, err := s.keys.Encrypt([]byte(approval.Verifier.Reveal()), oauthApprovalPlace(stateHash))
	if err != nil {
		return "", fmt.Errorf("encrypt the verifier: %w", err)
	}
	err = s.change(ctx, actor, func(op *operation) error {
		if err := op.DeleteExpiredOAuthApprovals(ctx); err != nil {
			return fmt.Errorf("remove expired approvals: %w", err)
		}
		err := op.DeleteOldestOAuthApprovals(ctx, db.DeleteOldestOAuthApprovalsParams{OwnerID: actor.userID, Kept: maxOAuthApprovals - 1})
		if err != nil {
			return fmt.Errorf("remove old approvals: %w", err)
		}
		err = op.CreateOAuthApproval(ctx, db.CreateOAuthApprovalParams{
			StateHash: stateHash, OwnerID: actor.userID, AppID: app.ID, ConnectionID: connection,
			EncryptedVerifier: verifier.Data, EncryptionKeyID: verifier.KeyID, MaxAge: oauthMaxAge,
		})
		if err != nil {
			return fmt.Errorf("store the approval: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return s.mastodonClient(actor.userID, origin, misskey.Key{}).ApprovalURL(approval), nil
}

// OAuthReturn is what a server adds to the callback after an approval.
type OAuthReturn struct {
	// App is the parameter that the callback had already.
	App         string
	State, Code config.Secret
}

// CompleteOAuth is CompleteMiAuth for a Mastodon server.
func (s *Service) CompleteOAuth(ctx context.Context, actor Actor, back OAuthReturn) (Revocation, error) {
	if actor.kind != KindUser {
		return Revocation{}, ErrNotAllowed
	}
	stateHash := hashOAuthState(back.State.Reveal())
	var pending db.OauthApproval
	var app db.OauthApp
	err := s.change(ctx, actor, func(op *operation) (err error) {
		pending, err = op.TakeOAuthApproval(ctx, db.TakeOAuthApprovalParams{StateHash: stateHash, OwnerID: actor.userID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read the approval: %w", err)
		}
		if app, err = op.GetOAuthApp(ctx, pending.AppID); err != nil {
			return fmt.Errorf("read the application: %w", err)
		}
		return nil
	})
	if err != nil {
		return Revocation{}, err
	}
	// The approval is used up. A code that another server has sent must not
	// go to this one.
	if back.App != app.ID.String() {
		return Revocation{}, ErrNotFound
	}
	verifier, err := s.keys.Decrypt(
		secret.Value{KeyID: pending.EncryptionKeyID, Data: pending.EncryptedVerifier}, oauthApprovalPlace(stateHash))
	if err != nil {
		return Revocation{}, fmt.Errorf("decrypt the verifier: %w", err)
	}
	return s.redeem(ctx, actor, app, mastodon.NewSecret(string(verifier)), mastodon.NewSecret(back.Code.Reveal()), pending.ConnectionID)
}

// redeem gets the token for a code, and connects the account or replaces the
// key of a connection.
func (s *Service) redeem(ctx context.Context, actor Actor, app db.OauthApp, verifier, code mastodon.Secret, connection *uuid.UUID) (Revocation, error) {
	origin, err := s.parseServer(app.Origin)
	if err != nil {
		return Revocation{}, err
	}
	opened, err := s.openApp(app)
	if err != nil {
		return Revocation{}, err
	}
	ctx, release, err := s.reserveOAuth(ctx, app.OwnerID, app.Origin)
	if err != nil {
		return Revocation{}, err
	}
	defer release()
	grant, err := s.mastodonClient(app.OwnerID, origin, misskey.Key{}).
		Redeem(ctx, mastodon.Approval{App: opened, RedirectURI: redirectURI(app), Verifier: verifier}, code)
	var refused *mastodon.Error
	if errors.As(err, &refused) && refused.Code == "invalid_grant" {
		return Revocation{}, fmt.Errorf("%w: %w", ErrNotApproved, err)
	}
	if err != nil {
		return Revocation{}, fromMastodon(err)
	}

	key := newKey{key: misskey.NewKey(grant.Token.Reveal()), software: SoftwareMastodon, app: &app.ID, by: "oauth"}
	client := mastodonKey{s.mastodonClient(app.OwnerID, origin, key.key), &opened, permissionsOf(grant.Scopes)}
	result, err := s.useToken(ctx, actor, app.OwnerID, origin, client, key, connection)
	if err != nil {
		// Nobody else has the token, unless it is one that mikao had already.
		if revokeErr := s.revokeUnused(ctx, app.OwnerID, app.Origin, key.key, client, uuid.UUID{}); revokeErr != nil {
			err = &UnrevokedKeyError{Err: err, Cause: revokeErr, Software: SoftwareMastodon}
		}
		return Revocation{}, err
	}
	s.forgetUnusedApps(ctx, app.OwnerID, app.Origin)
	return result, nil
}

// forgetUnusedApps removes the applications of an owner at a server from which
// nobody has a token any more, and for which mikao would not ask again as it
// needs other scopes now. The server itself keeps them. The caller must hold
// the reservation, and be done with revoking.
func (s *Service) forgetUnusedApps(ctx context.Context, ownerID uuid.UUID, origin string) {
	ctx, cancel := detached(ctx)
	defer cancel()
	// If this fails, the next time is good enough.
	_ = db.New(s.pool).DeleteUnusedOAuthApps(ctx, db.DeleteUnusedOAuthAppsParams{
		OwnerID: ownerID, Origin: origin, Scopes: strings.Join(mastodonScopes, " "),
	})
}

func (s *Service) useToken(ctx context.Context, actor Actor, ownerID uuid.UUID, origin netguard.Origin, client keyClient, key newKey, connection *uuid.UUID) (Revocation, error) {
	account, err := s.inspect(ctx, client)
	if err != nil {
		return Revocation{}, err
	}
	if connection != nil {
		return s.replaceKey(ctx, actor, *connection, key, account)
	}
	c, err := s.createConnection(ctx, actor, ownerID, origin, key, account)
	return Revocation{Connection: c}, err
}

// revokeUnused revokes a token of a Mastodon server, unless a connection
// other than except has it: the server gives the same one out again as long
// as it is valid. The caller must hold the reservation.
func (s *Service) revokeUnused(ctx context.Context, ownerID uuid.UUID, origin string, token misskey.Key, client keyClient, except uuid.UUID) error {
	reading, cancel := detached(ctx)
	defer cancel()
	others, err := db.New(s.pool).ListTokensOn(reading, db.ListTokensOnParams{OwnerID: ownerID, Origin: origin})
	if err != nil {
		return fmt.Errorf("look who has the token: %w", err)
	}
	for _, c := range others {
		if c.ID == except {
			continue
		}
		other, err := s.decryptKey(c)
		if err != nil {
			return fmt.Errorf("another connection may have the token: %w", err)
		}
		if other.Reveal() == token.Reveal() {
			return nil
		}
	}
	return revokeKey(ctx, client)
}

// CodeApproval is an approval for which the server shows a code that
// somebody has to copy. It is kept by whoever began it, and nowhere else.
type CodeApproval struct {
	// URL is the page of the server on which its user approves mikao.
	URL string

	app        db.OauthApp
	verifier   mastodon.Secret
	connection *uuid.UUID
}

// BeginByCode prepares connecting an account on a Mastodon server to a user,
// by a code that the server shows. It is for the command line, to which no
// server can send a browser. The server must have been checked with
// CheckNewServer.
func (s *Service) BeginByCode(ctx context.Context, actor Actor, ownerID uuid.UUID, server string) (CodeApproval, error) {
	origin, err := s.parseServer(server)
	if err != nil {
		return CodeApproval{}, err
	}
	return s.beginByCode(ctx, actor, ownerID, origin, nil)
}

// BeginByCodeAgain is BeginByCode for replacing the token of a connection.
func (s *Service) BeginByCodeAgain(ctx context.Context, actor Actor, id uuid.UUID) (CodeApproval, error) {
	c, err := s.replaceable(ctx, actor, id)
	if err != nil {
		return CodeApproval{}, err
	}
	if Software(c.Software) != SoftwareMastodon {
		return CodeApproval{}, &InputError{"account", "is not on a Mastodon server"}
	}
	origin, err := s.origin(c.Connection)
	if err != nil {
		return CodeApproval{}, err
	}
	return s.beginByCode(ctx, actor, c.OwnerID, origin, &id)
}

func (s *Service) beginByCode(ctx context.Context, actor Actor, ownerID uuid.UUID, origin netguard.Origin, connection *uuid.UUID) (CodeApproval, error) {
	if actor.kind != KindCommandLine {
		return CodeApproval{}, ErrNotAllowed
	}
	app, approval, err := s.prepareApproval(ctx, actor, ownerID, origin, outOfBand)
	if err != nil {
		return CodeApproval{}, err
	}
	return CodeApproval{
		URL: s.mastodonClient(ownerID, origin, misskey.Key{}).ApprovalURL(approval),
		app: app, verifier: approval.Verifier, connection: connection,
	}, nil
}

// CompleteByCode connects the account, or replaces the key of the connection
// for which the approval was begun.
func (s *Service) CompleteByCode(ctx context.Context, actor Actor, a CodeApproval, code config.Secret) (Revocation, error) {
	if actor.kind != KindCommandLine {
		return Revocation{}, ErrNotAllowed
	}
	text := strings.TrimSpace(code.Reveal())
	if text == "" {
		return Revocation{}, &InputError{"code", "is empty"}
	}
	return s.redeem(ctx, actor, a.app, a.verifier, mastodon.NewSecret(text), a.connection)
}
