package service

import "fmt"

// How many items a page has, at most, by default and if asked for.
const (
	DefaultLimit = 50
	MaxLimit     = 200
)

// PageRequest asks for a part of a list.
type PageRequest struct {
	// After is the Next of the page before, or empty for the first.
	After string
	// Limit is how many items to return at most; 0 means DefaultLimit.
	Limit int
}

// Page is a part of a list.
type Page[T any] struct {
	Items []T
	// Next asks for the page after this one. It is empty on the last.
	Next string
}

// rows returns how many rows to read: one more than the limit, which
// tells whether there is another page.
func (r PageRequest) rows() (int32, error) {
	switch {
	case r.Limit == 0:
		return DefaultLimit + 1, nil
	case r.Limit < 0 || r.Limit > MaxLimit:
		return 0, &InputError{"limit", fmt.Sprintf("must be between 1 and %d", MaxLimit)}
	}
	return int32(r.Limit) + 1, nil
}

// newPage makes a page of what was read with a limit of rows. position
// returns what After must be to continue behind an item.
func newPage[Row, T any](read []Row, rows int32, convert func(Row) (T, error), position func(Row) string) (Page[T], error) {
	page := Page[T]{Items: []T{}}
	if len(read) == int(rows) {
		read = read[:rows-1]
		page.Next = position(read[len(read)-1])
	}
	for _, row := range read {
		item, err := convert(row)
		if err != nil {
			return Page[T]{}, err
		}
		page.Items = append(page.Items, item)
	}
	return page, nil
}
