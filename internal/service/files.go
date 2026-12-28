package service

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"uuid"

	"mikao/internal/misskey"
)

const (
	// maxUpload is the largest file that mikao passes on, whatever the
	// server allows. Its bytes are never kept, only passed on.
	maxUpload = 1 << 30
	// uploadsPerUser is how many files a user uploads at the same time.
	// Further ones wait, for uploadWait at most.
	uploadsPerUser = 3
	uploadWait     = 30 * time.Second
	// MaxDescription is Misskey's limit for the description of a file.
	MaxDescription = 512
	maxFileName    = 200
)

// fileLimit returns how large a file may be.
func fileLimit(server misskey.Meta) int64 {
	if server.MaxFileSize > 0 {
		return min(server.MaxFileSize, maxUpload)
	}
	return maxUpload
}

// NewFile is a file to upload.
type NewFile struct {
	Name        string
	Description string
	Sensitive   bool
	// Size is the length of Content, which must be known.
	Size    int64
	Content io.Reader
}

// UploadFile stores a file in the drive of an account, for a note. It
// passes Content on while it reads it. If it fails, nothing was stored,
// unless the outcome is unknown.
//
// Only ctx limits how long it takes: callers must end it if Content gets
// stuck.
func (s *Service) UploadFile(ctx context.Context, actor Actor, id uuid.UUID, f NewFile) (misskey.DriveFile, error) {
	switch {
	case f.Size <= 0:
		return misskey.DriveFile{}, &InputError{"file", "is empty"}
	case f.Size > maxUpload:
		return misskey.DriveFile{}, tooLarge(maxUpload)
	}
	if err := checkDescription(f.Description); err != nil {
		return misskey.DriveFile{}, err
	}
	var file misskey.DriveFile
	err := s.useConnection(ctx, actor, id, ActionConnectionUpload, func(ctx context.Context, a *activeAccount) error {
		waiting, cancel := context.WithTimeout(ctx, uploadWait)
		defer cancel()
		leave, err := s.uploads.Enter(waiting, a.connection.OwnerID)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return fmt.Errorf("other uploads are running: %w", misskey.ErrBusy)
		}
		defer leave()
		if limit := fileLimit(a.limits(ctx)); f.Size > limit {
			return tooLarge(limit)
		}
		file, err = a.Upload(ctx, misskey.NewFile{
			Name: fileName(f.Name), Comment: f.Description, Sensitive: f.Sensitive, Size: f.Size, Content: f.Content,
		})
		if err != nil {
			return err
		}
		return a.checkFile(file)
	})
	if err != nil {
		return misskey.DriveFile{}, explainRefusal(err)
	}
	return file, nil
}

func tooLarge(limit int64) error {
	return &InputError{"file", fmt.Sprintf("is larger than the %d MiB that are allowed", limit>>20)}
}

// DescribeFile changes the description of a file that was uploaded, and
// whether it is sensitive.
func (s *Service) DescribeFile(ctx context.Context, actor Actor, id uuid.UUID, fileID, description string, sensitive bool) (misskey.DriveFile, error) {
	if !remoteIDPattern.MatchString(fileID) {
		return misskey.DriveFile{}, &InputError{"file", "is not the id of a file"}
	}
	if err := checkDescription(description); err != nil {
		return misskey.DriveFile{}, err
	}
	var file misskey.DriveFile
	err := s.useConnection(ctx, actor, id, ActionConnectionUpload, func(ctx context.Context, a *activeAccount) (err error) {
		if isBlank(description) {
			description = ""
		}
		file, err = a.DescribeFile(ctx, fileID, description, sensitive)
		if err != nil {
			return err
		}
		return a.checkFile(file)
	})
	if err != nil {
		return misskey.DriveFile{}, explainRefusal(err)
	}
	return file, nil
}

// checkFile refuses what a server says about a file if the file could not
// be attached to a note afterwards.
func (a *activeAccount) checkFile(f misskey.DriveFile) error {
	if !remoteIDPattern.MatchString(f.ID) {
		return fmt.Errorf("the server describes a file in an unknown way: %w", misskey.ErrNotMisskey)
	}
	return a.checkAnswer(f)
}

func checkDescription(text string) error {
	if !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxDescription {
		return &InputError{"description", fmt.Sprintf("is longer than %d characters", MaxDescription)}
	}
	return nil
}

// fileName makes a name such that Misskey accepts it. It keeps the end,
// which says what sort of file it is.
func fileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || !unicode.IsPrint(r) {
			return '_'
		}
		return r
	}, strings.ToValidUTF8(name, "_"))
	for strings.Contains(name, "..") {
		name = strings.ReplaceAll(name, "..", ".")
	}
	runes := []rune(strings.TrimSpace(name))
	for len(utf16.Encode(runes)) > maxFileName {
		middle := max(len(runes)-20, 0)
		runes = append(runes[:max(middle-1, 0)], runes[middle:]...)
	}
	return string(runes)
}

func isBlank(text string) bool { return strings.TrimSpace(text) == "" }
