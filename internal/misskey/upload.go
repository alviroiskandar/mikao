package misskey

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"strconv"
	"sync/atomic"
)

// NewFile is a file to upload.
type NewFile struct {
	Name      string
	Comment   string // describes the file
	Sensitive bool
	// Size is the length of Content, or 0 if it is not known.
	Size    int64
	Content io.Reader
}

// Upload stores a file in the account's drive, passing Content on while
// reading it. If Content fails, its error is in the chain and nothing was
// stored. After a failure, a Read of Content that had begun may still be
// running.
//
// A server may take a file for one that it has got a moment ago, and answer
// with that. It gets Comment then, if there is one: without one, it keeps
// what a note may need that has it already.
func (c *Client) Upload(ctx context.Context, f NewFile) (DriveFile, error) {
	body, err := newUploadBody(f)
	if err != nil {
		return DriveFile{}, err
	}
	defer func() { _ = body.Close() }()
	var file DriveFile
	err = c.do(ctx, request{endpoint: uploadEndpoint, file: body, write: true, decode: func(data []byte) error {
		return created(data, &file, &file.ID)
	}})
	if err == nil && f.Comment != "" && file.Comment != f.Comment {
		return c.DescribeFile(ctx, file.ID, f.Comment, file.Sensitive)
	}
	return file, err
}

const uploadEndpoint = "drive/files/create"

// DescribeFile sets the description of a file in the account's drive and
// whether it is sensitive. An empty comment removes the one it has. The
// code is RESTRICTED_BY_ROLE if the account may not say that the file is
// not sensitive after all.
func (c *Client) DescribeFile(ctx context.Context, id, comment string, sensitive bool) (DriveFile, error) {
	params := struct {
		FileID    string  `json:"fileId"`
		Comment   *string `json:"comment"`
		Sensitive bool    `json:"isSensitive"`
	}{FileID: id, Sensitive: sensitive}
	if comment != "" {
		params.Comment = &comment
	}
	var file DriveFile
	err := c.do(ctx, request{endpoint: "drive/files/update", params: params, write: true, decode: func(data []byte) error {
		return created(data, &file, &file.ID)
	}})
	return file, err
}

// uploadBody is a form with a file, produced while it is read.
type uploadBody struct {
	contentType string
	length      int64 // -1 if not known

	head, tail *bytes.Reader
	content    io.Reader
	size, read int64
	ended      bool // content is

	closed atomic.Bool
	// complete is set once the end of the form was handed out. Misskey
	// stores nothing before it has seen it.
	complete  atomic.Bool
	sourceErr atomic.Pointer[error]
}

func newUploadBody(f NewFile) (*uploadBody, error) {
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	fields := [][2]string{
		// Otherwise Misskey returns an existing file with the same content,
		// whatever its name, comment and sensitivity.
		{"force", "true"},
		{"isSensitive", strconv.FormatBool(f.Sensitive)},
	}
	if f.Name != "" {
		// Misskey misreads a name outside ASCII in the header of the file.
		fields = append(fields, [2]string{"name", f.Name})
	}
	if f.Comment != "" {
		fields = append(fields, [2]string{"comment", f.Comment})
	}
	for _, field := range fields {
		if err := w.WriteField(field[0], field[1]); err != nil {
			return nil, err
		}
	}
	// "blob" is what browsers call a file without a name.
	if _, err := w.CreateFormFile("file", "blob"); err != nil {
		return nil, err
	}
	head := form.Len()
	if err := w.Close(); err != nil {
		return nil, err
	}
	b := &uploadBody{
		contentType: w.FormDataContentType(),
		length:      -1,
		head:        bytes.NewReader(form.Bytes()[:head]),
		tail:        bytes.NewReader(form.Bytes()[head:]),
		content:     f.Content,
		size:        f.Size,
	}
	if f.Size > 0 {
		b.length = int64(form.Len()) + f.Size
	}
	return b, nil
}

func (b *uploadBody) Read(p []byte) (int, error) {
	if b.closed.Load() {
		return 0, errors.New("upload has ended")
	}
	if len(p) == 0 {
		return 0, nil
	}
	if b.head.Len() > 0 {
		return b.head.Read(p)
	}
	if !b.ended {
		n, err := b.content.Read(p)
		b.read += int64(n)
		b.ended = errors.Is(err, io.EOF)
		if b.size > 0 && (b.read > b.size || b.ended && b.read < b.size) {
			return 0, b.fail(fmt.Errorf("size is not %d bytes as announced", b.size))
		}
		if err != nil && !b.ended {
			return n, b.fail(err)
		}
		if n > 0 || !b.ended {
			return n, nil
		}
	}
	n, err := b.tail.Read(p)
	if b.tail.Len() == 0 {
		b.complete.Store(true)
	}
	return n, err
}

func (b *uploadBody) fail(err error) error {
	err = fmt.Errorf("%s: reading the file: %w", uploadEndpoint, err)
	b.sourceErr.Store(&err)
	return err
}

// Close makes net/http stop reading, which it may do after the call has
// returned.
func (b *uploadBody) Close() error {
	b.closed.Store(true)
	return nil
}
