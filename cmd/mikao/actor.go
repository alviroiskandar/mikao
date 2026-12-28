package main

import (
	"fmt"
	"os"
	"os/user"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxOperatorCharacters = 64

// osUser returns the name the audit log gets for whoever runs the command
// line, such as "root (alice)". First comes the user the process runs as,
// which the kernel vouches for. The name in parentheses is only what the
// environment says: sudo sets SUDO_USER, and MIKAO_OPERATOR is for
// "docker exec", which does not tell who called it.
func osUser(uid int, lookup func(uid string) (*user.User, error), getenv func(string) string) (string, error) {
	id := strconv.Itoa(uid)
	// A container may have no entry for the user, or no passwd file.
	name := "uid " + id
	if entry, err := lookup(id); err == nil && usableName(entry.Username) {
		name = entry.Username
	}
	for _, variable := range []string{"MIKAO_OPERATOR", "SUDO_USER"} {
		operator := getenv(variable)
		if operator == "" {
			continue
		}
		if !usableName(operator) {
			return "", usageError(fmt.Sprintf("%s must have at most %d characters, all of them printable",
				variable, maxOperatorCharacters))
		}
		if operator == name {
			return name, nil
		}
		return name + " (" + operator + ")", nil
	}
	return name, nil
}

func usableName(name string) bool {
	return strings.TrimSpace(name) != "" && utf8.ValidString(name) &&
		utf8.RuneCountInString(name) <= maxOperatorCharacters &&
		!strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) })
}

// currentOSUser is osUser for this process. It does not use user.Current,
// which believes $USER if there is no passwd entry.
func currentOSUser() (string, error) {
	return osUser(os.Getuid(), user.LookupId, os.Getenv)
}
