package formfile

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"strings"
	"testing"
	"testing/iotest"
)

func TestForm(t *testing.T) {
	for _, size := range []int64{0, 3} {
		b, err := New([][2]string{{"description", "a \"b\"\r\nc"}}, "name.png", iotest.OneByteReader(strings.NewReader("abc")), size)
		if err != nil {
			t.Fatal(err)
		}
		if b.Complete() {
			t.Error("complete before it was read")
		}
		read, err := io.ReadAll(b)
		if err != nil || !b.Complete() || b.Err() != nil {
			t.Fatalf("got %v, %v", err, b.Err())
		}
		if want := int64(len(read)); size > 0 && b.Length() != want || size == 0 && b.Length() != -1 {
			t.Errorf("the length of %d bytes is given as %d", want, b.Length())
		}
		_, parameters, err := mime.ParseMediaType(b.ContentType())
		if err != nil {
			t.Fatal(err)
		}
		form, err := multipart.NewReader(strings.NewReader(string(read)), parameters["boundary"]).ReadForm(1 << 20)
		if err != nil {
			t.Fatal(err)
		}
		file := form.File["file"][0]
		if form.Value["description"][0] != "a \"b\"\r\nc" || file.Filename != "name.png" || file.Size != 3 {
			t.Errorf("got %+v, %+v", form.Value, file)
		}
	}
}

func TestFileThatCannotBeRead(t *testing.T) {
	broken := errors.New("gone")
	for name, content := range map[string]io.Reader{
		"short": strings.NewReader("ab"), "long": strings.NewReader("abcd"), "broken": io.MultiReader(strings.NewReader("a"), iotest.ErrReader(broken)),
	} {
		b, err := New(nil, "a", content, 3)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadAll(b); err == nil || b.Err() == nil || b.Complete() || errors.Is(err, broken) != (name == "broken") {
			t.Errorf("%s: got %v, %v", name, err, b.Err())
		}
	}
}
