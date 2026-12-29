package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"mikao/internal/db"
)

const (
	// MaxAccountSets is how many choices of accounts a user can save.
	MaxAccountSets = 20
	// MaxSetName is how many characters their names have.
	MaxSetName = 50
)

// AccountSet is a choice of accounts that a user has saved, to post from all
// of them. It is only a help for choosing: whoever posts names the accounts,
// not the set, so that a set cannot change between looking and posting.
type AccountSet struct {
	ID      uuid.UUID
	OwnerID uuid.UUID
	Name    string
	// Accounts are those that still exist, in any state, the oldest first.
	Accounts []Connection
	// Missing counts those that were removed since the set was saved.
	Missing int
}

// ListAccountSets returns the sets of a user by their names: the actor's own,
// or for the command line those of anybody.
func (s *Service) ListAccountSets(ctx context.Context, actor Actor, ownerID uuid.UUID) ([]AccountSet, error) {
	var sets []AccountSet
	err := s.read(ctx, actor, func(op *operation) error {
		if err := op.checkSetOwner(ctx, ownerID); err != nil {
			return err
		}
		rows, err := op.ListAccountSets(ctx, ownerID)
		if err != nil {
			return fmt.Errorf("list the account sets: %w", err)
		}
		sets, err = op.accountSets(ctx, rows)
		return err
	})
	return sets, err
}

// FindAccountSet returns the set with a name. Without an owner, the command
// line gets that of whoever has one, or ErrSeveralOwners.
func (s *Service) FindAccountSet(ctx context.Context, actor Actor, name string, ownerID *uuid.UUID) (AccountSet, error) {
	if ownerID == nil && actor.kind == KindUser {
		ownerID = &actor.userID
	}
	var found AccountSet
	err := s.read(ctx, actor, func(op *operation) error {
		rows, err := op.FindAccountSets(ctx, db.FindAccountSetsParams{Name: strings.TrimSpace(name), OwnerID: ownerID})
		switch {
		case err != nil:
			return fmt.Errorf("find the account set: %w", err)
		case len(rows) == 0 || !op.mayUse(rows[0].OwnerID):
			return ErrNotFound
		case len(rows) > 1:
			return ErrSeveralOwners
		}
		sets, err := op.accountSets(ctx, rows)
		if err == nil {
			found = sets[0]
		}
		return err
	})
	return found, err
}

// CreateAccountSet saves a choice of accounts under a name, for the user who
// owns them.
func (s *Service) CreateAccountSet(ctx context.Context, actor Actor, name string, accounts []uuid.UUID) (AccountSet, error) {
	name, err := checkSet(name, accounts)
	if err != nil {
		return AccountSet{}, err
	}
	return s.saveAccountSet(ctx, actor, accounts, func(op *operation, ownerID uuid.UUID) (db.AccountSet, error) {
		// Another one that is made at the same time has to count.
		if err := op.LockNewAccountSets(ctx, ownerID); err != nil {
			return db.AccountSet{}, fmt.Errorf("lock the user's new account sets: %w", err)
		}
		n, err := op.CountAccountSetsOf(ctx, ownerID)
		if err != nil {
			return db.AccountSet{}, fmt.Errorf("count the account sets: %w", err)
		}
		if n >= MaxAccountSets {
			return db.AccountSet{}, ErrTooManySets
		}
		return op.CreateAccountSet(ctx, db.CreateAccountSetParams{
			ID: uuid.NewV7(), OwnerID: ownerID, Name: name, ConnectionIds: accounts,
		})
	})
}

// ChangeAccountSet gives a set another name and other accounts.
func (s *Service) ChangeAccountSet(ctx context.Context, actor Actor, id uuid.UUID, name string, accounts []uuid.UUID) (AccountSet, error) {
	name, err := checkSet(name, accounts)
	if err != nil {
		return AccountSet{}, err
	}
	return s.saveAccountSet(ctx, actor, accounts, func(op *operation, ownerID uuid.UUID) (db.AccountSet, error) {
		now, err := op.lockAccountSet(ctx, id)
		if err != nil {
			return db.AccountSet{}, err
		}
		if now.OwnerID != ownerID {
			return db.AccountSet{}, &InputError{"accounts", "belong to another user than the set"}
		}
		if err := op.DeleteAccountSetMembers(ctx, id); err != nil {
			return db.AccountSet{}, err
		}
		return op.ChangeAccountSet(ctx, db.ChangeAccountSetParams{ID: id, Name: name, ConnectionIds: accounts})
	})
}

// saveAccountSet writes a set with its accounts, which must all belong to one
// user for whom the actor may use them. They cannot go meanwhile.
func (s *Service) saveAccountSet(ctx context.Context, actor Actor, accounts []uuid.UUID, write func(op *operation, ownerID uuid.UUID) (db.AccountSet, error)) (AccountSet, error) {
	var saved AccountSet
	accounts = slices.Clone(accounts)
	slices.SortFunc(accounts, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	err := s.change(ctx, actor, func(op *operation) error {
		var owner db.User
		for i, id := range accounts {
			c, err := op.shareConnection(ctx, id)
			switch {
			case errors.Is(err, ErrNotFound):
				return ErrAccountNotFound
			case err != nil:
				return err
			case i > 0 && c.OwnerID != owner.ID:
				return &InputError{"accounts", "belong to several users"}
			}
			owner = c.owner
		}
		row, err := write(op, owner.ID)
		if err != nil {
			return setWriteError(err)
		}
		if err := op.AddAccountSetMembers(ctx, db.AddAccountSetMembersParams{SetID: row.ID, ConnectionIds: accounts}); err != nil {
			return fmt.Errorf("write the accounts of a set: %w", err)
		}
		sets, err := op.accountSets(ctx, []db.AccountSet{row})
		if err != nil {
			return err
		}
		saved = sets[0]
		return op.recordSet(ctx, ActionUserSaveAccountSet, owner, row.Name)
	})
	return saved, err
}

// DeleteAccountSet deletes a set. The accounts in it stay.
func (s *Service) DeleteAccountSet(ctx context.Context, actor Actor, id uuid.UUID) error {
	return s.change(ctx, actor, func(op *operation) error {
		now, err := op.lockAccountSet(ctx, id)
		if err != nil {
			return err
		}
		if err := op.DeleteAccountSet(ctx, id); err != nil {
			return fmt.Errorf("delete the account set: %w", err)
		}
		owner, err := op.GetUser(ctx, now.OwnerID)
		if err != nil {
			return fmt.Errorf("read the owner: %w", err)
		}
		return op.recordSet(ctx, ActionUserDeleteAccountSet, owner, now.Name)
	})
}

// recordSet records what the command line does with the sets of a user.
func (op *operation) recordSet(ctx context.Context, action Action, owner db.User, name string) error {
	if op.actor.kind != KindCommandLine {
		return nil
	}
	return op.record(ctx, action, &owner.ID, owner.Name, Details{"set": name})
}

func (op *operation) lockAccountSet(ctx context.Context, id uuid.UUID) (db.AccountSet, error) {
	row, err := op.GetAccountSetForUpdate(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !op.mayUse(row.OwnerID) {
		return db.AccountSet{}, ErrNotFound
	}
	if err != nil {
		return db.AccountSet{}, fmt.Errorf("read the account set: %w", err)
	}
	return row, nil
}

func (op *operation) checkSetOwner(ctx context.Context, ownerID uuid.UUID) error {
	if !op.mayUse(ownerID) {
		return ErrNotFound
	}
	_, err := op.GetUser(ctx, ownerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func (op *operation) accountSets(ctx context.Context, rows []db.AccountSet) ([]AccountSet, error) {
	sets, places, ids := make([]AccountSet, len(rows)), map[uuid.UUID]int{}, make([]uuid.UUID, len(rows))
	for i, row := range rows {
		sets[i] = AccountSet{ID: row.ID, OwnerID: row.OwnerID, Name: row.Name, Accounts: []Connection{}, Missing: int(row.SavedWith)}
		places[row.ID], ids[i] = i, row.ID
	}
	members, err := op.ListAccountSetMembers(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("list the accounts of the sets: %w", err)
	}
	for _, m := range members {
		set := &sets[places[m.SetID]]
		set.Accounts = append(set.Accounts, newConnection(m.Connection, ""))
		set.Missing--
	}
	return sets, nil
}

func checkSet(name string, accounts []uuid.UUID) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", &InputError{"name", "is missing"}
	case !utf8.ValidString(name) || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }):
		return "", &InputError{"name", "has characters that do not show"}
	case utf8.RuneCountInString(name) > MaxSetName:
		return "", &InputError{"name", fmt.Sprintf("is longer than %d characters", MaxSetName)}
	case len(accounts) == 0:
		return "", &InputError{"accounts", "are missing"}
	case len(accounts) > MaxTargets:
		return "", &InputError{"accounts", fmt.Sprintf("are more than %d", MaxTargets)}
	}
	for i, id := range accounts {
		if slices.Contains(accounts[:i], id) {
			return "", &InputError{"accounts", "have one of them twice"}
		}
	}
	return name, nil
}

func setWriteError(err error) error {
	var pgErr *pgconn.PgError
	const uniqueViolation = "23505"
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation && pgErr.ConstraintName == "account_sets_name_idx" {
		return ErrNameTaken
	}
	return err
}
