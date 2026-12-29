package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/db"
)

// ColumnKind says what a column of advanced mode shows.
type ColumnKind string

// The kinds. They are stored, so they must not change. More can be added.
const (
	ColumnHome          ColumnKind = "home"
	ColumnLocal         ColumnKind = "local"
	ColumnSocial        ColumnKind = "social"
	ColumnGlobal        ColumnKind = "global"
	ColumnNotifications ColumnKind = "notifications"
	ColumnScheduled     ColumnKind = "scheduled"
	ColumnUser          ColumnKind = "user"
)

var columnKinds = []ColumnKind{
	ColumnHome, ColumnLocal, ColumnSocial, ColumnGlobal, ColumnNotifications, ColumnScheduled, ColumnUser,
}

// Values returns the kinds as text, for the TypeScript of the pages.
func (ColumnKind) Values() []string {
	values := make([]string, 0, len(columnKinds))
	for _, kind := range columnKinds {
		values = append(values, string(kind))
	}
	return values
}

// The limits of a layout. web/src/advanced/layout.ts has them, too, and
// columns.css a class for each width and share.
const (
	MaxColumns     = 20
	minColumnWidth = 280
	maxColumnWidth = 800
	columnStep     = 20
	maxColumnShare = 12
	maxColumnUser  = 512
)

// ColumnLayout is how a user has arranged the columns of advanced mode.
type ColumnLayout struct {
	// Version counts the changes. It is 0 if there has been none.
	Version int64 `json:"version"`
	// Places stand side by side, from left to right.
	Places []ColumnPlace `json:"places"`
	// Quiet has the ids of the connections whose columns are not live.
	Quiet []string `json:"quiet"`
}

// ColumnPlace has one column, or several one below the other.
type ColumnPlace struct {
	// Width is in pixels.
	Width   int      `json:"width"`
	Columns []Column `json:"columns"`
}

// Column shows a part of one account.
type Column struct {
	// ID tells the columns of the layout apart.
	ID string `json:"id"`
	// Connection is the id of the connection.
	Connection string     `json:"connection"`
	Kind       ColumnKind `json:"kind"`
	// User is whose profile it is, as in the URL of the page, or empty for
	// other kinds.
	User string `json:"user"`
	// Share is how much of the height it takes, in relation to the shares
	// of the others in its place.
	Share int `json:"share"`
}

var columnID = regexp.MustCompile(`^[a-z0-9]{1,16}$`)

func (l ColumnLayout) check() error {
	problem := func(text string) error { return &InputError{"layout", text} }
	seen := map[string]bool{}
	for _, place := range l.Places {
		if place.Width < minColumnWidth || place.Width > maxColumnWidth || place.Width%columnStep != 0 {
			return problem(fmt.Sprintf("has a width that is not from %d to %d in steps of %d", minColumnWidth, maxColumnWidth, columnStep))
		}
		if len(place.Columns) == 0 {
			return problem("has a place without a column")
		}
		for _, c := range place.Columns {
			if !columnID.MatchString(c.ID) || seen[c.ID] {
				return problem("has a column without an id of its own")
			}
			seen[c.ID] = true
			if !slices.Contains(columnKinds, c.Kind) {
				return problem("has a column of an unknown kind")
			}
			if c.Share < 1 || c.Share > maxColumnShare {
				return problem(fmt.Sprintf("has a share that is not from 1 to %d", maxColumnShare))
			}
			if (c.Kind == ColumnUser) != (c.User != "") {
				return problem("must name a user in columns for one, and in no others")
			}
			if c.User != "" {
				name, err := ParseUserName(c.User, "")
				if err != nil || name.String() != c.User || len(c.User) > maxColumnUser {
					return problem("has a column for a user with a wrong name")
				}
			}
		}
	}
	if len(seen) > MaxColumns {
		return problem(fmt.Sprintf("has more than %d columns", MaxColumns))
	}
	return nil
}

// only returns the layout without what belongs to other connections, such
// as those that have been removed.
func (l ColumnLayout) only(connections []uuid.UUID) ColumnLayout {
	known := map[string]bool{}
	for _, id := range connections {
		known[id.String()] = true
	}
	left := ColumnLayout{Version: l.Version, Places: []ColumnPlace{}, Quiet: []string{}}
	for _, place := range l.Places {
		columns := []Column{}
		for _, c := range place.Columns {
			if known[c.Connection] {
				columns = append(columns, c)
			}
		}
		if len(columns) > 0 {
			left.Places = append(left.Places, ColumnPlace{place.Width, columns})
		}
	}
	for _, id := range l.Quiet {
		if known[id] && !slices.Contains(left.Quiet, id) {
			left.Quiet = append(left.Quiet, id)
		}
	}
	return left
}

// ReadColumns returns the acting user's layout. The command line has none.
func (s *Service) ReadColumns(ctx context.Context, actor Actor) (ColumnLayout, error) {
	if actor.kind != KindUser {
		return ColumnLayout{}, ErrNotAllowed
	}
	var layout ColumnLayout
	err := s.read(ctx, actor, func(op *operation) error {
		row, err := op.GetColumnLayout(ctx, actor.userID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("read the columns: %w", err)
		}
		if err == nil {
			if err := json.Unmarshal(row.Layout, &layout); err != nil {
				return fmt.Errorf("read the columns: %w", err)
			}
		}
		layout.Version = row.Version
		layout, err = op.ownColumns(ctx, layout)
		return err
	})
	return layout, err
}

// ChangeColumns replaces the acting user's layout and returns it as it is
// now. Its version must be the one that they have seen: if there is another
// one since, the answer is ErrColumnsChanged. Columns of connections that are
// not theirs, or not any more, are left out.
func (s *Service) ChangeColumns(ctx context.Context, actor Actor, layout ColumnLayout) (ColumnLayout, error) {
	if actor.kind != KindUser {
		return ColumnLayout{}, ErrNotAllowed
	}
	if err := layout.check(); err != nil {
		return ColumnLayout{}, err
	}
	err := s.change(ctx, actor, func(op *operation) (err error) {
		layout, err = op.ownColumns(ctx, layout)
		if err != nil {
			return err
		}
		data, err := json.Marshal(layout)
		if err != nil {
			return fmt.Errorf("write the columns: %w", err)
		}
		stored, err := op.StoreColumnLayout(ctx, db.StoreColumnLayoutParams{
			UserID: actor.userID, Layout: data, Seen: layout.Version,
		})
		if err != nil {
			return fmt.Errorf("store the columns: %w", err)
		}
		if stored == 0 {
			return ErrColumnsChanged
		}
		layout.Version++
		return nil
	})
	if err != nil {
		return ColumnLayout{}, err
	}
	return layout, nil
}

func (op *operation) ownColumns(ctx context.Context, layout ColumnLayout) (ColumnLayout, error) {
	own, err := op.ListConnectionIDs(ctx, op.actor.userID)
	if err != nil {
		return ColumnLayout{}, fmt.Errorf("list the connections: %w", err)
	}
	return layout.only(own), nil
}
