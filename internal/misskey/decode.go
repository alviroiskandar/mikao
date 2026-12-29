package misskey

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

	// What follows is only for servers of other software. More means that the
	// server says that the list goes on, however short the page is, and
	// Preparing that it is still making the list.
	More, Preparing bool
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
	p := Page[T]{Items: []T{}}
	var err error
	p.Last, p.Dropped, err = eachElement(data, func(v T) { p.Items = append(p.Items, v) })
	if err != nil {
		return Page[T]{}, err
	}
	return p, nil
}

// eachElement calls use with the elements of a list that can be
// understood. After an error the whole list is bad. It keeps none of the
// elements: space for all of them would take many times the size of a
// list that has nothing but zeros.
func eachElement[T element](data []byte, use func(T)) (last string, dropped int, err error) {
	list := json.NewDecoder(bytes.NewReader(data))
	begin, err := list.Token()
	if err != nil {
		return "", 0, decodeError(err)
	}
	if begin != json.Delim('[') {
		return "", 0, errors.New("the answer is not a list")
	}
	var raw json.RawMessage
	for list.More() {
		if err := list.Decode(&raw); err != nil {
			return "", 0, decodeError(err)
		}
		var id struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &id) == nil && id.ID != "" {
			last = id.ID
		}
		v, err := decodeOne[T](raw)
		if err != nil {
			dropped++
			continue
		}
		use(v)
	}
	if _, err := list.Token(); err != nil { // the end of the list
		return "", 0, decodeError(err)
	}
	if _, err := list.Token(); !errors.Is(err, io.EOF) {
		return "", 0, errors.New("something follows the list")
	}
	return last, dropped, nil
}

// decodeError describes err without quoting the answer.
func decodeError(err error) error {
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) {
		return fmt.Errorf("unexpected type for %q", wrongType.Field)
	}
	return errors.New("the answer cannot be decoded")
}
