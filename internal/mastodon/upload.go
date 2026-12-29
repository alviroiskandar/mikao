package mastodon

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"mikao/internal/formfile"
	"mikao/internal/netguard"
)

// uploadLimits leave time to pass a file on from a browser with a slow
// connection. The caller's context may end it earlier.
var uploadLimits = netguard.Limits{Total: 30 * time.Minute, Body: 1 << 20}

// NewMedia is a file to upload.
type NewMedia struct {
	// Name should have the ending of its type. Mastodon looks at the content,
	// but for sound at the name as well.
	Name        string
	Description string
	// Size is the length of Content.
	Size    int64
	Content io.Reader
}

// UploadMedia stores a file for a post, passing Content on while reading it.
// If Content fails, its error is in the chain and nothing was stored. After a
// failure, a Read of Content that had begun may still be running.
//
// ready is false as long as the server works on the file, as for videos: no
// post can have it before that. Media tells when it is done. The server allows
// 30 files in half an hour, and deletes one that no post has after a day; see
// MediaTime.
func (c *Client) UploadMedia(ctx context.Context, f NewMedia) (m Media, ready bool, err error) {
	var fields [][2]string
	if f.Description != "" {
		fields = append(fields, [2]string{"description", f.Description})
	}
	r := request{method: http.MethodPost, path: "/api/v2/media", change: true}
	if r.file, err = formfile.New(fields, f.Name, f.Content, f.Size); err != nil {
		return Media{}, false, err
	}
	defer func() { _ = r.file.Close() }()
	r.decode = func(a answer) error {
		ready = a.status != http.StatusAccepted
		return created(a.body, &m, &m.ID)
	}
	err = c.do(ctx, r)
	return m, ready, err
}

// Media returns a file that belongs to no post yet. One that does, or that the
// server has deleted, is ErrNotFound. ErrRefused means that the server could
// not process it. See UploadMedia for ready.
func (c *Client) Media(ctx context.Context, id string) (m Media, ready bool, err error) {
	r, err := about("/api/v1/media/:id", id)
	if err != nil {
		return Media{}, false, err
	}
	r.decode = func(a answer) error {
		ready = a.status != http.StatusPartialContent
		return created(a.body, &m, &m.ID)
	}
	err = c.do(ctx, r)
	return m, ready, err
}

// DescribeMedia changes the description of a file, as long as it belongs to no
// post.
func (c *Client) DescribeMedia(ctx context.Context, id, description string) (Media, error) {
	r, err := about("/api/v1/media/:id", id)
	if err != nil {
		return Media{}, err
	}
	var m Media
	r.method, r.change, r.form = http.MethodPut, true, url.Values{"description": {description}}
	r.decode = func(a answer) error { return created(a.body, &m, &m.ID) }
	err = c.do(ctx, r)
	return m, err
}

// MediaTime returns when a file was uploaded, by the clock of the server,
// which its id has in it.
func MediaTime(id string) (time.Time, bool) {
	number, err := strconv.ParseUint(id, 10, 63)
	if err != nil {
		return time.Time{}, false
	}
	return time.UnixMilli(int64(number >> 16)), true
}
