package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/authz"
	"mikao/internal/db"
	"mikao/internal/netguard"
)

// SettingKind says what the values of a setting are.
type SettingKind string

// The kinds of settings, with the text of their values. This text is what
// the database, the audit log, commands and pages hold.
const (
	// SettingSwitch is "true" or "false".
	SettingSwitch SettingKind = "switch"
	// SettingServers is AnyServer, or the URLs of servers in order,
	// separated by spaces.
	SettingServers SettingKind = "servers"
	// SettingNumber is a whole number.
	SettingNumber SettingKind = "number"
)

// AnyServer is the value of a SettingServers that lists none. It is a
// word, so that a value that got lost cannot mean it.
const AnyServer = "any"

// Setting is a system setting.
type Setting struct {
	Name        string
	Kind        SettingKind
	Title       string
	Description string
	Default     string
	Value       string
}

// The settings. Each is defined here and nowhere else; the page and the
// commands show whatever is in definitions. Names are stored, so they
// must not change.
var (
	allowedServers = setting[[]string]{
		Setting: Setting{
			Name:    "allowed-servers",
			Kind:    SettingServers,
			Title:   "Allowed servers",
			Default: AnyServer,
			Description: "The servers on which users may connect accounts. " +
				"Accounts that are connected already stay connected.",
		},
		parse: parseServers,
		clean: cleanServers,
	}
	newConnections = setting[bool]{
		Setting: Setting{
			Name:    "new-connections",
			Kind:    SettingSwitch,
			Title:   "New connections",
			Default: "true",
			Description: "Users may connect further accounts. " +
				"Accounts that are connected already stay connected.",
		},
		parse: parseSwitch,
		clean: cleanSwitch,
	}

	// What a connection may have in Redis is limited, so this also limits
	// what a user may have there.
	connectionsPerUser = numberSetting(1, 1000, Setting{
		Name:    "connections-per-user",
		Title:   "Connections per user",
		Default: "20",
		Description: "How many accounts a user may connect. " +
			"Those who have more keep them.",
	})

	definitions = []definition{newConnections, allowedServers, connectionsPerUser}
)

// setting is a setting whose values are of type T in Go.
type setting[T any] struct {
	Setting // without Value
	// parse reads a value that clean has returned.
	parse func(text string) (T, error)
	// clean checks what somebody typed and returns the text for it that
	// is stored, which is the same for equal values.
	clean func(guard *netguard.Guard, text string) (string, error)
}

// definition is a setting of any type.
type definition interface {
	describe() Setting
	check(text string) error
	cleaned(guard *netguard.Guard, text string) (string, error)
}

func (s setting[T]) describe() Setting { return s.Setting }

func (s setting[T]) check(text string) error {
	_, err := s.parse(text)
	return err
}

func (s setting[T]) cleaned(guard *netguard.Guard, text string) (string, error) {
	return s.clean(guard, text)
}

// read returns the value as of the operation's transaction. Operations
// must not keep it, so that a change applies to the next one, whether it
// was made here or on the command line.
func (s setting[T]) read(ctx context.Context, op *operation) (T, error) {
	text, err := op.settingText(ctx, s)
	if err != nil {
		var none T
		return none, err
	}
	value, err := s.parse(text)
	if err != nil {
		return value, unreadable(s, err)
	}
	return value, nil
}

func findDefinition(name string) (definition, error) {
	for _, d := range definitions {
		if d.describe().Name == name {
			return d, nil
		}
	}
	return nil, ErrNotFound
}

// settingText returns what is stored, or the default.
func (op *operation) settingText(ctx context.Context, d definition) (string, error) {
	about := d.describe()
	text, err := op.GetSetting(ctx, about.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return about.Default, nil
	}
	if err != nil {
		return "", fmt.Errorf("read the setting %s: %w", about.Name, err)
	}
	return text, nil
}

// setting returns a setting with its value. One that cannot be read is an
// error and not taken for the default, which may allow more.
func (op *operation) setting(ctx context.Context, d definition) (Setting, error) {
	about := d.describe()
	var err error
	about.Value, err = op.settingText(ctx, d)
	if err != nil {
		return Setting{}, err
	}
	if err := d.check(about.Value); err != nil {
		return Setting{}, unreadable(d, err)
	}
	return about, nil
}

func unreadable(d definition, err error) error {
	return fmt.Errorf("%w: %s: %w", ErrSettingUnreadable, d.describe().Name, err)
}

// ListSettings returns all settings. Only superadmins may read them.
func (s *Service) ListSettings(ctx context.Context, actor Actor) ([]Setting, error) {
	list := make([]Setting, 0, len(definitions))
	err := s.read(ctx, actor, func(op *operation) error {
		if !op.allowed(authz.ChangeSettings, "") {
			return ErrNotAllowed
		}
		for _, d := range definitions {
			about, err := op.setting(ctx, d)
			if err != nil {
				return err
			}
			list = append(list, about)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return list, nil
}

// GetSetting returns one setting.
func (s *Service) GetSetting(ctx context.Context, actor Actor, name string) (Setting, error) {
	if err := s.mayTake(ctx, actor, authz.ChangeSettings); err != nil {
		return Setting{}, err
	}
	d, err := findDefinition(name)
	if err != nil {
		return Setting{}, err
	}
	var about Setting
	err = s.read(ctx, actor, func(op *operation) (err error) {
		if !op.allowed(authz.ChangeSettings, "") {
			return ErrNotAllowed
		}
		about, err = op.setting(ctx, d)
		return err
	})
	return about, err
}

// SettingChange is a setting as it is after a change.
type SettingChange struct {
	Setting
	// Previous is the value before, or empty if it could not be read.
	Previous string
}

// ChangeSetting gives a setting another value. seen is the value on which
// the actor based the decision: if somebody has changed it since, the
// answer is ErrSettingChanged. Without it the change is made in any case,
// and the caller must show Previous.
func (s *Service) ChangeSetting(ctx context.Context, actor Actor, name, value string, seen *string) (SettingChange, error) {
	if err := s.mayTake(ctx, actor, authz.ChangeSettings); err != nil {
		return SettingChange{}, err
	}
	d, err := findDefinition(name)
	if err != nil {
		return SettingChange{}, err
	}
	value, err = d.cleaned(s.guard, value)
	if err != nil {
		return SettingChange{}, err
	}
	return s.storeSetting(ctx, actor, d, value, seen)
}

// ResetSetting gives a setting its default. It is also the way out if the
// stored value cannot be read.
func (s *Service) ResetSetting(ctx context.Context, actor Actor, name string) (SettingChange, error) {
	if err := s.mayTake(ctx, actor, authz.ChangeSettings); err != nil {
		return SettingChange{}, err
	}
	d, err := findDefinition(name)
	if err != nil {
		return SettingChange{}, err
	}
	return s.storeSetting(ctx, actor, d, d.describe().Default, nil)
}

func (s *Service) storeSetting(ctx context.Context, actor Actor, d definition, value string, seen *string) (SettingChange, error) {
	change := SettingChange{Setting: d.describe()}
	change.Value = value
	err := s.change(ctx, actor, func(op *operation) error {
		if !op.allowed(authz.ChangeSettings, "") {
			return ErrNotAllowed
		}
		if err := op.LockSettings(ctx); err != nil {
			return fmt.Errorf("lock the settings: %w", err)
		}
		before, err := op.settingText(ctx, d)
		if err != nil {
			return err
		}
		if d.check(before) == nil {
			change.Previous = before
		}
		if before == value {
			return nil
		}
		if seen != nil && *seen != before {
			return ErrSettingChanged
		}
		if value == change.Default {
			err = op.DeleteSetting(ctx, change.Name)
		} else {
			err = op.StoreSetting(ctx, db.StoreSettingParams{Name: change.Name, Value: value})
		}
		if err != nil {
			return fmt.Errorf("write the setting %s: %w", change.Name, err)
		}
		return op.record(ctx, ActionSettingChange, nil, change.Name, Details{"from": before, "to": value})
	})
	if err != nil {
		return SettingChange{}, err
	}
	return change, nil
}

// checkNewConnection returns ErrConnectionsClosed, ErrServerNotAllowed or
// ErrTooManyConnections unless the owner may get a connection to an
// account on the server. Superadmins and the command line are no
// exception, as they can change the settings.
//
// Whatever connects an account calls it twice: before it asks the server
// for anything, and in the transaction that stores the connection, after
// LockNewConnections. It is not for connections that exist, not even when
// they get another key.
func (op *operation) checkNewConnection(ctx context.Context, ownerID uuid.UUID, origin netguard.Origin) error {
	open, err := newConnections.read(ctx, op)
	if err != nil {
		return err
	}
	if !open {
		return ErrConnectionsClosed
	}
	servers, err := allowedServers.read(ctx, op)
	if err != nil {
		return err
	}
	if len(servers) > 0 && !slices.Contains(servers, origin.String()) {
		return ErrServerNotAllowed
	}
	_, reached, err := op.connectionLimit(ctx, ownerID)
	if err != nil {
		return err
	}
	if reached {
		return ErrTooManyConnections
	}
	return nil
}

func (op *operation) connectionLimit(ctx context.Context, ownerID uuid.UUID) (limit int, reached bool, err error) {
	limit, err = connectionsPerUser.read(ctx, op)
	if err != nil {
		return 0, false, err
	}
	n, err := op.CountConnectionsOf(ctx, ownerID)
	if err != nil {
		return 0, false, fmt.Errorf("count the connections: %w", err)
	}
	return limit, n >= int64(limit), nil
}

// ConnectionLimit returns how many accounts a user may connect, and
// whether the acting user has that many or more.
func (s *Service) ConnectionLimit(ctx context.Context, actor Actor) (limit int, reached bool, err error) {
	err = s.read(ctx, actor, func(op *operation) error {
		limit, reached, err = op.connectionLimit(ctx, actor.userID)
		return err
	})
	return limit, reached, err
}

// NewConnectionsOpen reports whether further accounts may be connected at
// all, so that nobody is offered what is refused. Everybody may know it.
func (s *Service) NewConnectionsOpen(ctx context.Context, actor Actor) (open bool, err error) {
	err = s.read(ctx, actor, func(op *operation) error {
		open, err = newConnections.read(ctx, op)
		return err
	})
	return open, err
}

func parseSwitch(text string) (bool, error) {
	switch text {
	case "true", "false":
		return text == "true", nil
	}
	return false, fmt.Errorf("%q is neither true nor false", text)
}

func cleanSwitch(_ *netguard.Guard, text string) (string, error) {
	on, err := parseSwitch(strings.ToLower(strings.TrimSpace(text)))
	if err != nil {
		return "", &InputError{"value", "must be true or false"}
	}
	return strconv.FormatBool(on), nil
}

func numberSetting(lowest, highest int, about Setting) setting[int] {
	about.Kind = SettingNumber
	parse := func(text string) (int, error) {
		n, err := strconv.Atoi(text)
		if err != nil || n < lowest || n > highest {
			return 0, fmt.Errorf("%q is not a number from %d to %d", text, lowest, highest)
		}
		return n, nil
	}
	return setting[int]{
		Setting: about,
		parse:   parse,
		clean: func(_ *netguard.Guard, text string) (string, error) {
			n, err := parse(strings.TrimSpace(text))
			if err != nil {
				return "", &InputError{"value", fmt.Sprintf("must be a whole number from %d to %d", lowest, highest)}
			}
			return strconv.Itoa(n), nil
		},
	}
}

// parseServers returns the URLs of servers, or none for AnyServer. It
// does not ask netguard, whose exempt hosts may have changed since: a
// server that is no longer possible does no harm in the list.
func parseServers(text string) ([]string, error) {
	if text == AnyServer {
		return nil, nil
	}
	servers := strings.Fields(text)
	if len(servers) == 0 {
		return nil, errors.New("it is empty")
	}
	return servers, nil
}

func cleanServers(guard *netguard.Guard, text string) (string, error) {
	typed := strings.FieldsFunc(text, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	switch {
	case len(typed) == 0:
		return "", &InputError{"value", `is empty; "` + AnyServer + `" allows every server`}
	case len(typed) == 1 && typed[0] == AnyServer:
		return AnyServer, nil
	case guard == nil:
		return "", errors.New("this service was made without a guard for servers")
	}
	var servers []string
	for _, server := range typed {
		origin, err := guard.Parse(server)
		if err != nil {
			problem := "is not a host name or a URL without a path"
			switch {
			case errors.Is(err, netguard.ErrNotHTTPS):
				problem = "does not use HTTPS"
			case errors.Is(err, netguard.ErrAddressNotAllowed):
				problem = "is not a public host name"
			}
			return "", &InputError{"value", fmt.Sprintf("has %q, which %s", server, problem)}
		}
		servers = append(servers, origin.String())
	}
	slices.Sort(servers)
	return strings.Join(slices.Compact(servers), " "), nil
}
