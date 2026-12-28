package mastodon

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// isID reports whether a text has the form of Mastodon's ids and cursors.
func isID(text string) bool {
	return len(text) > 0 && len(text) <= 20 && strings.Trim(text, "0123456789") == ""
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

// decodeError describes err without quoting the answer.
func decodeError(err error) error {
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) {
		return fmt.Errorf("unexpected type for %q", wrongType.Field)
	}
	return errors.New("the answer cannot be decoded")
}
