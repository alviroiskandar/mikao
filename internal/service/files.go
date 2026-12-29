package service

import (
	"context"
	"fmt"
	"io"
	"mime"
	"path"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"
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
	var file misskey.DriveFile
	err := s.useConnection(ctx, actor, id, ActionConnectionUpload, func(ctx context.Context, a *activeAccount) error {
		if err := a.checkFileWords(ctx, f.Description, f.Sensitive); err != nil {
			return err
		}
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
		if limit := a.Limits(ctx).fileLimit(f.Name); f.Size > limit {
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
	var file misskey.DriveFile
	err := s.useConnection(ctx, actor, id, ActionConnectionUpload, func(ctx context.Context, a *activeAccount) (err error) {
		if err := a.checkFileWords(ctx, description, sensitive); err != nil {
			return err
		}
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

// checkFileWords checks what somebody says about a file. The server is asked
// only if what mikao knows of its kind does not decide.
func (a *activeAccount) checkFileWords(ctx context.Context, description string, sensitive bool) error {
	if sensitive && a.can().SensitiveNotes {
		return &InputError{"sensitive", "is said of the whole post on this server"}
	}
	limits := Software(a.connection.Software).limits()
	if limits.DescriptionLimit == 0 && description != "" {
		limits = a.Limits(ctx)
	}
	return limits.checkDescription(description)
}

// fileLimit is how many bytes a file of this name may have.
func (l Limits) fileLimit(name string) int64 {
	kind, _, _ := strings.Cut(mime.TypeByExtension(strings.ToLower(path.Ext(name))), "/")
	// A picture that moves can count as a video.
	if l.ImageLimit > 0 && kind == "image" && !strings.EqualFold(path.Ext(name), ".gif") {
		return l.ImageLimit
	}
	return l.FileLimit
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
