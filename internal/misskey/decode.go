package misskey

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Paging selects a part of a list. Misskey orders a list from new to
// old, unless only SinceID is given: then it starts with the oldest one
// after SinceID.
type Paging struct {
	SinceID string `json:"sinceId,omitempty"` // only newer ones
	UntilID string `json:"untilId,omitempty"` // only older ones
	Limit   int    `json:"limit,omitempty"`   // 1 to 100; Misskey's default is 10
}

// Page is a part of a list, in Misskey's order. A page with fewer items
// than the limit is not always the last one: Misskey filters some lists
// after reading them.
type Page[T any] struct {
	Items []T
	// Last is the ID of the last element, for getting the page after this
	// one. It is empty if the answer was.
	Last string
	// Dropped counts elements that could not be understood.
	Dropped int
}

// element is what an answer consists of. It is valid if it has the
// fields that everything relies on.
type element interface{ valid() bool }

func decodeOne[T element](data []byte) (T, error) {
	var v, none T
	if err := json.Unmarshal(data, &v); err != nil {
		return none, decodeError(err)
	}
	if !v.valid() {
		return none, errors.New("the answer lacks essential fields")
	}
	return v, nil
}

func decodePage[T element](data []byte) (Page[T], error) {
	var raw []json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return Page[T]{}, decodeError(err)
	}
	if raw == nil {
		return Page[T]{}, errors.New("the answer is not a list")
	}
	p := Page[T]{Items: make([]T, 0, len(raw))}
	for _, r := range raw {
		var id struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(r, &id) == nil && id.ID != "" {
			p.Last = id.ID
		}
		v, err := decodeOne[T](r)
		if err != nil {
			p.Dropped++
			continue
		}
		p.Items = append(p.Items, v)
	}
	return p, nil
}

// decodeError describes err without quoting the answer.
func decodeError(err error) error {
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) {
		return fmt.Errorf("unexpected type for %q", wrongType.Field)
	}
	return errors.New("the answer cannot be decoded")
}
