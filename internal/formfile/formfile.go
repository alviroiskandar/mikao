// Package formfile makes the body of an upload: a form with some fields and a
// file, which is passed on while it is read and never kept.
package formfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"sync/atomic"
)

// Body is the form, for an http.Request.
type Body struct {
	contentType string
	length      int64

	head, tail *bytes.Reader
	content    io.Reader
	size, read int64
	ended      bool // content is

	closed    atomic.Bool
	complete  atomic.Bool
	sourceErr atomic.Pointer[error]
}

// New returns a form with these fields and then the file, which has the name
// "file" in it and is called name. size is the length of content, or 0 if it
// is not known.
func New(fields [][2]string, name string, content io.Reader, size int64) (*Body, error) {
	var form bytes.Buffer
	w := multipart.NewWriter(&form)
	for _, field := range fields {
		if err := w.WriteField(field[0], field[1]); err != nil {
			return nil, err
		}
	}
	if _, err := w.CreateFormFile("file", name); err != nil {
		return nil, err
	}
	head := form.Len()
	if err := w.Close(); err != nil {
		return nil, err
	}
	b := &Body{
		contentType: w.FormDataContentType(),
		length:      -1,
		head:        bytes.NewReader(form.Bytes()[:head]),
		tail:        bytes.NewReader(form.Bytes()[head:]),
		content:     content,
		size:        size,
	}
	if size > 0 {
		b.length = int64(form.Len()) + size
	}
	return b, nil
}

// ContentType is what the header of that name must say.
func (b *Body) ContentType() string { return b.contentType }

// Length is that of the whole form, or -1 if it is not known.
func (b *Body) Length() int64 { return b.length }

// Complete reports whether the end of the form was handed out. A server
// stores nothing before it has seen it.
func (b *Body) Complete() bool { return b.complete.Load() }

// Err returns why the file could not be read, or nil.
func (b *Body) Err() error {
	if err := b.sourceErr.Load(); err != nil {
		return *err
	}
	return nil
}

func (b *Body) Read(p []byte) (int, error) {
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

func (b *Body) fail(err error) error {
	err = fmt.Errorf("reading the file: %w", err)
	b.sourceErr.Store(&err)
	return err
}

// Close makes net/http stop reading, which it may do after the call has
// returned.
func (b *Body) Close() error {
	b.closed.Store(true)
	return nil
}
