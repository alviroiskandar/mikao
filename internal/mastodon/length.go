package mastodon

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// entities are what counts for less or more than it is long: an address, or
// the name of a user. web/src/notes/length.ts has the same, and
// testdata/lengths.json samples for both.
var entities = regexp.MustCompile(`(?i)(https?://(?:[\p{L}\p{N}_-]+\.)+\p{L}[\p{L}\p{N}-]*(?::\d+)?(?:[/?#][^\s<>"]*)?)|` +
	`(@[a-z0-9_]+(?:[.-]+[a-z0-9_]+)*)(@[\p{L}\p{N}_]+(?:[.-]+[\p{L}\p{N}_]+)*)?`)

// Length counts a text and its content warning as Mastodon does: what looks
// like one character is one, an address in the text counts as perURL and the
// name of a user without the host. The server takes some rare addresses for
// longer or shorter than this does, and its releases differ in that.
func Length(text, spoilerText string, perURL int) int {
	return graphemeCount(spoilerText) + characters(text, perURL)
}

func characters(text string, perURL int) int {
	total := 0
	for text != "" {
		found := entities.FindStringSubmatchIndex(text)
		if found == nil {
			break
		}
		start, end := found[0], found[1]
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		isURL := found[2] >= 0
		if start > 0 && (isWord(before) || isURL && strings.ContainsRune("@$#", before) || !isURL && strings.ContainsRune("=/", before)) {
			// A part of something else. What follows its first character can
			// be an entity.
			total += graphemeCount(text[:start+1])
			text = text[start+1:]
			// Not at the beginning of the text any more.
			if skip := strings.IndexFunc(text, func(r rune) bool { return !isWord(r) }); skip != 0 {
				if skip < 0 {
					skip = len(text)
				}
				total += graphemeCount(text[:skip])
				text = text[skip:]
			}
			continue
		}
		total += graphemeCount(text[:start])
		if isURL {
			end = start + len(withoutEnd(text[start:end]))
			total += perURL
		} else {
			total += found[5] - found[4] // ASCII
		}
		text = text[end:]
	}
	return total + graphemeCount(text)
}

func graphemeCount(text string) (n int) {
	for all := graphemes.FromString(text); all.Next(); {
		n++
	}
	return n
}

func isWord(r rune) bool { return r == '_' || unicode.In(r, unicode.L, unicode.M, unicode.N) }

// withoutEnd leaves out what ends the sentence and not the address.
func withoutEnd(url string) string {
	for {
		last := url[len(url)-1]
		if !strings.ContainsRune(".,;:!?'\")]}", rune(last)) || last == ')' && strings.Count(url, "(") >= strings.Count(url, ")") {
			return url
		}
		url = url[:len(url)-1]
	}
}
