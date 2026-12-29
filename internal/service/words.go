package service

import (
	"regexp"
	"strings"

	"mikao/internal/misskey"
)

// ownWords finds what WordsPosts has other words for in what mikao says.
var ownWords = regexp.MustCompile(`\b([Rr]e)?([Nn])ote(s|d)?\b`)

// Say puts a sentence of mikao, which speaks of notes, into the words. It is
// for fixed sentences only: whatever somebody else has written stays as it is,
// so nothing of that may be in it.
func (w Words) Say(sentence string) string {
	if w != WordsPosts {
		return sentence
	}
	return ownWords.ReplaceAllStringFunc(sentence, func(word string) string {
		parts := ownWords.FindStringSubmatch(word)
		ending := parts[3]
		switch {
		case parts[1] == "Re":
			return "Boost" + boostEnding(ending)
		case parts[1] != "":
			return "boost" + boostEnding(ending)
		case parts[2] == "N":
			return "Post" + ending
		}
		return "post" + ending
	})
}

func boostEnding(ending string) string {
	if ending == "d" {
		return "ed"
	}
	return ending
}

// Visibility names a visibility as the users of the server know it.
func (w Words) Visibility(v misskey.Visibility) string {
	if w == WordsPosts {
		switch v {
		case misskey.VisibilityHome:
			return "quiet public"
		case misskey.VisibilitySpecified:
			return "private mention"
		}
	}
	return string(v)
}

// SayInput is Say for an InputError, whose sentence can name users.
func (w Words) SayInput(e *InputError) string {
	if strings.Contains(e.Problem, "@") {
		return e.Error()
	}
	return w.Say(e.Error())
}
