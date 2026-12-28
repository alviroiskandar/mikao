package service

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"uuid"

	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/secret"
	"mikao/internal/totp"
)

const (
	recoveryCodes = 10
	// recoveryCodeLetters give 120 random bits. With fewer than 112, NIST
	// SP 800-63B-4 asks for a hash that takes as much work as that of a
	// password.
	recoveryCodeLetters = 24
	// maxCodeBytes is above every way to write a code.
	maxCodeBytes = 256
)

// Proof is what users show again to change how they log in.
type Proof struct {
	Password config.Secret
	// Code is one from the app or a recovery code. Without a second login
	// step it does not matter.
	Code config.Secret
}

// secondStep is how somebody has passed the second login step.
type secondStep string

const (
	notNeeded      secondStep = ""
	byApp          secondStep = "app"
	byRecoveryCode secondStep = "recovery_code"
)

// addTo tells in an entry of the audit log which step it was.
func (step secondStep) addTo(details Details) Details {
	if step != notNeeded {
		details["second_step"] = string(step)
	}
	return details
}

// passSecondStep accepts a code of a user who needs one, once: whatever
// else the operation does happens only if nobody has used the code before.
// The operation must have locked the user, for sharing at least.
//
// ErrCodeRequired means that there is none, and ErrWrongCode that it is not
// right or has been used.
func (s *Service) passSecondStep(ctx context.Context, op *operation, user db.User, given config.Secret) (secondStep, error) {
	if !user.Totp {
		return notNeeded, nil
	}
	if len(given.Reveal()) > maxCodeBytes {
		return "", ErrWrongCode
	}
	code := plainCode(given)
	switch {
	case code == "":
		return "", ErrCodeRequired
	case isAppCode(code):
		return byApp, s.useAppCode(ctx, op, user.ID, code)
	}
	used, err := op.UseRecoveryCode(ctx, db.UseRecoveryCodeParams{
		UserID: user.ID, CodeHash: hashToken(config.NewSecret(code)),
	})
	if err != nil {
		return "", fmt.Errorf("use a recovery code: %w", err)
	}
	if used == 0 {
		return "", ErrWrongCode
	}
	return byRecoveryCode, nil
}

func (s *Service) useAppCode(ctx context.Context, op *operation, user uuid.UUID, code string) error {
	row, err := op.GetTOTPSecretForUpdate(ctx, user)
	if errors.Is(err, pgx.ErrNoRows) {
		// It was given up with its encryption key. The recovery codes
		// still work.
		return ErrWrongCode
	}
	if err != nil {
		return fmt.Errorf("read the secret of the second step: %w", err)
	}
	plain, err := s.keys.Decrypt(secret.Value{KeyID: row.EncryptionKeyID, Data: row.EncryptedSecret}, totpPlace(user))
	if err != nil {
		return fmt.Errorf("secret of the second step of %s: %w", user, err)
	}
	if len(plain) != len(totp.Secret{}) {
		return fmt.Errorf("secret of the second step of %s: it has %d bytes", user, len(plain))
	}
	step, ok := totp.Secret(plain).Match(code, s.now(), row.LastStep)
	if !ok {
		return ErrWrongCode
	}
	if err := op.UseTOTPStep(ctx, db.UseTOTPStepParams{UserID: user, LastStep: step}); err != nil {
		return fmt.Errorf("store the last code: %w", err)
	}
	return nil
}

// totpPlace is what the encrypted secret of a user is bound to. It differs
// from that of every connection, or a secret could be passed off as an
// access token and sent to a server.
func totpPlace(user uuid.UUID) []byte { return append([]byte("totp of user "), user[:]...) }

// plainCode returns a code without what people and apps put between its
// characters. Keyboards for Japanese, for example, write other digits.
func plainCode(given config.Secret) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return unicode.ToUpper(r)
	}, norm.NFKC.String(given.Reveal()))
}

// isAppCode tells codes from the app apart from recovery codes, which are
// longer and have letters.
func isAppCode(code string) bool {
	return len(code) == totp.Digits && !strings.ContainsFunc(code, func(r rune) bool { return r < '0' || r > '9' })
}

// newRecoveryCodes replaces the recovery codes of a user, whom the
// operation must have locked. They are stored nowhere.
func (op *operation) newRecoveryCodes(ctx context.Context, user uuid.UUID) ([]config.Secret, error) {
	if err := op.DeleteRecoveryCodes(ctx, user); err != nil {
		return nil, fmt.Errorf("remove the recovery codes: %w", err)
	}
	var codes []config.Secret
	var hashes [][]byte
	for range recoveryCodes {
		code := rand.Text()[:recoveryCodeLetters]
		hashes = append(hashes, hashToken(config.NewSecret(code)))
		var groups []string
		for group := range slices.Chunk([]byte(code), 4) {
			groups = append(groups, string(group))
		}
		codes = append(codes, config.NewSecret(strings.Join(groups, "-")))
	}
	if err := op.AddRecoveryCodes(ctx, db.AddRecoveryCodesParams{UserID: user, CodeHashes: hashes}); err != nil {
		return nil, fmt.Errorf("store the recovery codes: %w", err)
	}
	return codes, nil
}

// TOTP is the state of a user's second login step.
type TOTP struct {
	On bool
	// SecretLost means that codes from the app do not work any more, since
	// the key that encrypted the secret was given up.
	SecretLost bool
	// RecoveryCodes is how many are left.
	RecoveryCodes int64
}

// GetTOTP returns the state of the acting user's second login step.
func (s *Service) GetTOTP(ctx context.Context, actor Actor) (TOTP, error) {
	if actor.kind != KindUser {
		return TOTP{}, ErrNotAllowed
	}
	var state TOTP
	err := s.read(ctx, actor, func(op *operation) error {
		user, err := op.visibleUser(ctx, actor.userID)
		if err != nil || !user.Totp {
			return err
		}
		exists, err := op.TOTPSecretExists(ctx, user.ID)
		if err != nil {
			return fmt.Errorf("look for the secret of the second step: %w", err)
		}
		left, err := op.CountRecoveryCodes(ctx, user.ID)
		if err != nil {
			return fmt.Errorf("count the recovery codes: %w", err)
		}
		state = TOTP{On: true, SecretLost: !exists, RecoveryCodes: left}
		return nil
	})
	return state, err
}

// TOTPSetup is what an app needs to make codes.
type TOTPSetup struct {
	// Secret is for typing, and URI for a QR code. It holds the secret too.
	Secret, URI config.Secret
}

// BeginTOTP makes up a secret for the app of the acting user, who must know
// their password. Nothing is stored: EnableTOTP takes the secret back with
// a code. issuer is where the user logs in; the app shows it.
func (s *Service) BeginTOTP(ctx context.Context, actor Actor, password config.Secret, issuer string) (TOTPSetup, error) {
	user, err := s.verifyOwnPassword(ctx, actor, password)
	if err != nil {
		return TOTPSetup{}, err
	}
	if user.Totp {
		return TOTPSetup{}, ErrTOTPOn
	}
	made := totp.NewSecret()
	return TOTPSetup{config.NewSecret(made.Text()), config.NewSecret(made.URI(issuer, user.Name))}, nil
}

// EnableTOTP turns the second login step on for the acting user, who must
// know their password and show with a code that their app has the secret
// from BeginTOTP. It returns the recovery codes, which it stores as hashes
// only.
//
// It ends the user's sessions, which began without the second step. The one
// it returns takes the place of that in use. Of the browsers in which the
// user has logged in, only the one with this secret stays known: the others
// may belong to somebody who knows the password.
func (s *Service) EnableTOTP(ctx context.Context, actor Actor, password, setup, code config.Secret, client Client, browser config.Secret) (NewSession, []config.Secret, error) {
	before, err := s.verifyOwnPassword(ctx, actor, password)
	if err != nil {
		return NewSession{}, nil, err
	}
	if before.Totp {
		return NewSession{}, nil, ErrTOTPOn
	}
	shared, err := totp.ParseSecret(setup.Reveal())
	if err != nil {
		return NewSession{}, nil, &InputError{"secret", "is not the one that was shown"}
	}
	// Not ErrWrongCode: nobody learns anything by guessing here.
	step, ok := int64(0), false
	if len(code.Reveal()) <= maxCodeBytes {
		step, ok = shared.Match(plainCode(code), s.now(), 0)
	}
	if !ok {
		return NewSession{}, nil, &InputError{"code", "does not fit. Use the one that the app shows now, and check that the clock of its device is right"}
	}
	encrypted, err := s.keys.Encrypt(shared[:], totpPlace(before.ID))
	if err != nil {
		return NewSession{}, nil, err
	}

	var started NewSession
	var codes []config.Secret
	err = s.changeUsers(ctx, actor, func(op *operation) error {
		// If it was turned on since, this fails as well.
		user, err := op.stillVerified(ctx, before)
		if err != nil {
			return err
		}
		if user, err = op.TurnOnTOTP(ctx, user.ID); err != nil {
			return writeError(err)
		}
		err = op.AddTOTPSecret(ctx, db.AddTOTPSecretParams{
			UserID: user.ID, EncryptedSecret: encrypted.Data, EncryptionKeyID: encrypted.KeyID,
			LastStep: step, // The code cannot begin another session.
		})
		if err != nil {
			return fmt.Errorf("store the secret of the second step: %w", err)
		}
		if codes, err = op.newRecoveryCodes(ctx, user.ID); err != nil {
			return err
		}
		err = op.DeleteOtherKnownBrowsers(ctx, db.DeleteOtherKnownBrowsersParams{UserID: user.ID, Kept: hashToken(browser)})
		if err != nil {
			return fmt.Errorf("forget the browsers: %w", err)
		}
		started.User = newUser(user)
		if started.Token, err = op.startSession(ctx, user, client); err != nil {
			return err
		}
		return op.record(ctx, ActionUserEnableTOTP, &user.ID, user.Name, nil)
	})
	if err != nil {
		return NewSession{}, nil, err
	}
	return started, codes, nil
}

// DisableOwnTOTP turns the second login step of the acting user off and
// ends their sessions. The one it returns takes the place of that in use.
func (s *Service) DisableOwnTOTP(ctx context.Context, actor Actor, proof Proof, client Client) (NewSession, error) {
	var started NewSession
	err := s.withSecondStep(ctx, actor, proof, func(op *operation, user db.User, step secondStep) error {
		user, err := op.turnOffTOTP(ctx, user.ID)
		if err != nil {
			return err
		}
		started.User = newUser(user)
		if started.Token, err = op.startSession(ctx, user, client); err != nil {
			return err
		}
		return op.record(ctx, ActionUserDisableTOTP, &user.ID, user.Name, step.addTo(Details{}))
	})
	if err != nil {
		return NewSession{}, err
	}
	return started, nil
}

// RenewRecoveryCodes gives the acting user new recovery codes. The old ones
// stop working.
func (s *Service) RenewRecoveryCodes(ctx context.Context, actor Actor, proof Proof) ([]config.Secret, error) {
	var codes []config.Secret
	err := s.withSecondStep(ctx, actor, proof, func(op *operation, user db.User, step secondStep) (err error) {
		if codes, err = op.newRecoveryCodes(ctx, user.ID); err != nil {
			return err
		}
		return op.record(ctx, ActionUserRenewRecoveryCodes, &user.ID, user.Name, step.addTo(Details{}))
	})
	if err != nil {
		return nil, err
	}
	return codes, nil
}

// withSecondStep runs an operation on the second login step of the acting
// user, who must have one and pass it.
func (s *Service) withSecondStep(ctx context.Context, actor Actor, proof Proof, change func(*operation, db.User, secondStep) error) error {
	before, err := s.verifyOwnPassword(ctx, actor, proof.Password)
	if err != nil {
		return err
	}
	if !before.Totp {
		return ErrTOTPOff
	}
	return s.changeUsers(ctx, actor, func(op *operation) error {
		user, err := op.stillVerified(ctx, before)
		if err != nil {
			return err
		}
		step, err := s.passSecondStep(ctx, op, user, proof.Code)
		if err != nil {
			return err
		}
		return change(op, user, step)
	})
}

// DisableTOTP turns the second login step of a user off, for somebody who
// has lost their app and the recovery codes, and ends their sessions. Like
// ResetPassword, it does not work on oneself.
func (s *Service) DisableTOTP(ctx context.Context, actor Actor, id uuid.UUID) (User, error) {
	if actor.isUser(id) {
		return User{}, ErrNotAllowed
	}
	return s.changeUser(ctx, actor, id, authz.ManageUser, func(op *operation, user db.User) (db.User, error) {
		if !user.Totp {
			return user, nil
		}
		changed, err := op.turnOffTOTP(ctx, id)
		if err != nil {
			return db.User{}, err
		}
		return changed, op.record(ctx, ActionUserDisableTOTP, &id, user.Name, nil)
	})
}

func (op *operation) turnOffTOTP(ctx context.Context, id uuid.UUID) (db.User, error) {
	// This locks the user, so it comes first.
	user, err := op.TurnOffTOTP(ctx, id)
	if err != nil {
		return db.User{}, writeError(err)
	}
	if err := op.DeleteTOTPSecret(ctx, id); err != nil {
		return db.User{}, fmt.Errorf("remove the secret of the second step: %w", err)
	}
	if err := op.DeleteRecoveryCodes(ctx, id); err != nil {
		return db.User{}, fmt.Errorf("remove the recovery codes: %w", err)
	}
	op.endsAccess(id)
	return user, nil
}
