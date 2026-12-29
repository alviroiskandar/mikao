package misskey

import (
	"context"
	"io"
	"strconv"

	"mikao/internal/formfile"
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
	// "blob" is what browsers call a file without a name.
	body, err := formfile.New(fields, "blob", f.Content, f.Size)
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
