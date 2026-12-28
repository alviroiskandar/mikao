package mastodon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// Paging selects a part of a list of posts. The newest come first, whatever
// is selected.
type Paging struct {
	// Before asks for those before the one with this id.
	Before string
	// After asks for those that directly follow the one with this id.
	After string
	// Limit is how many at most; 0 is Mastodon's default. It gives no more
	// than 40 posts, or 80 users.
	Limit int
}

func (p Paging) query() url.Values {
	q := url.Values{}
	if p.Before != "" {
		q.Set("max_id", p.Before)
	}
	if p.After != "" {
		q.Set("min_id", p.After)
	}
	if p.Limit > 0 {
		q.Set("limit", strconv.Itoa(p.Limit))
	}
	return q
}

// Page is a part of a list, the newest first. It can have fewer than were
// asked for and not be the last one.
type Page[T any] struct {
	Items []T
	// Older is what Paging.Before must be for those before these, and Newer
	// what Paging.After must be for those after them. They are empty if the
	// server did not say, and Newer is for posts only.
	Older, Newer string
	// Dropped counts elements that could not be understood.
	Dropped int
	// Preparing means that the server is still making the list, as it does
	// for the home timeline of an account that was not used for long.
	Preparing bool
}

// cursors reads the header Link. Only the cursors are taken from its URLs:
// they are never opened, as the server could name another one there, which
// would get the token.
func cursors(h http.Header) (older, newer string) {
	for _, link := range strings.Split(strings.Join(h.Values("Link"), ","), ",") {
		target, parameters, _ := strings.Cut(link, ";")
		target = strings.TrimSpace(target)
		if !strings.HasPrefix(target, "<") || !strings.HasSuffix(target, ">") {
			continue
		}
		u, err := url.Parse(target[1 : len(target)-1])
		if err != nil {
			continue
		}
		q := u.Query()
		switch parameters = strings.ReplaceAll(parameters, " ", ""); {
		case strings.Contains(parameters, `rel="next"`):
			older = cursor(q.Get("max_id"))
		case strings.Contains(parameters, `rel="prev"`):
			newer = cursor(q.Get("min_id"))
		}
	}
	return older, newer
}

func cursor(text string) string {
	if !isID(text) {
		return ""
	}
	return text
}

func decodePage[T element](a answer) (Page[T], error) {
	p := Page[T]{Items: []T{}, Preparing: a.status == http.StatusPartialContent}
	var err error
	p.Dropped, err = eachElement(a.body, func(v T) { p.Items = append(p.Items, v) })
	if err != nil {
		return Page[T]{}, err
	}
	p.Older, p.Newer = cursors(a.header)
	return p, nil
}

// eachElement calls use with the elements of a list that can be
// understood. After an error the whole list is bad. It keeps none of the
// elements: space for all of them would take many times the size of a
// list that has nothing but zeros.
func eachElement[T element](data []byte, use func(T)) (dropped int, err error) {
	list := json.NewDecoder(bytes.NewReader(data))
	begin, err := list.Token()
	if err != nil {
		return 0, decodeError(err)
	}
	if begin != json.Delim('[') {
		return 0, errors.New("the answer is not a list")
	}
	var raw json.RawMessage
	for list.More() {
		if err := list.Decode(&raw); err != nil {
			return 0, decodeError(err)
		}
		v, err := decodeOne[T](raw)
		if err != nil {
			dropped++
			continue
		}
		use(v)
	}
	if _, err := list.Token(); err != nil { // the end of the list
		return 0, decodeError(err)
	}
	if _, err := list.Token(); !errors.Is(err, io.EOF) {
		return 0, errors.New("something follows the list")
	}
	return dropped, nil
}

func readPage[T element](ctx context.Context, c *Client, r request) (Page[T], error) {
	var p Page[T]
	r.list = true
	r.decode = func(a answer) (err error) {
		p, err = decodePage[T](a)
		return err
	}
	err := c.do(ctx, r)
	return p, err
}
