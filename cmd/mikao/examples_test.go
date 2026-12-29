package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The examples in the documentation name commands and options that exist.
// They are only parsed: nothing runs.
func TestExamplesAreValid(t *testing.T) {
	files, err := filepath.Glob("../../docs/cli/*.md")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, file := range files {
		if file == referenceFile {
			continue
		}
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		examples := 0
		for _, script := range shellBlocks(string(text)) {
			commands, err := shellCommands(script)
			if err != nil {
				t.Errorf("%s: %v in\n%s", file, err, script)
			}
			for _, words := range commands {
				args, ok := mikaoArguments(words)
				if !ok {
					continue
				}
				examples++
				if err := checkArguments(args); err != nil {
					t.Errorf("%s: mikao %s: %v", file, strings.Join(args, " "), err)
				}
			}
		}
		if examples == 0 {
			t.Errorf("%s: no examples were found", file)
		}
		checked += examples
	}
	if checked < 20 {
		t.Errorf("only %d examples were found in %q", checked, files)
	}
}

// checkArguments reports what is wrong with a command line as far as that
// is known before it runs.
func checkArguments(args []string) error {
	root := rootCommand()
	root.InitDefaultCompletionCmd()
	cmd, rest, err := root.Find(args)
	if err != nil {
		return err
	}
	cmd.InitDefaultHelpFlag()
	if err := cmd.ParseFlags(rest); err != nil {
		return err
	}
	if help, _ := cmd.Flags().GetBool("help"); help {
		return nil
	}
	if !cmd.HasParent() {
		return errors.New("there is no command")
	}
	set := cmd.Flag("set") // It names accounts too.
	if account := cmd.Flag("account"); account != nil && !account.Changed && (set == nil || !set.Changed) {
		return errors.New("--account is missing")
	}
	return errors.Join(cmd.ValidateArgs(cmd.Flags().Args()), cmd.ValidateFlagGroups())
}

// mikaoArguments returns the arguments that a shell command gives to mikao,
// or false if it does not run it. The function of the shell in the guide
// passes on what it gets, which says nothing.
func mikaoArguments(words []string) ([]string, bool) {
	inDocker := len(words) > 2 && words[0] == "docker" && words[1] == "compose" && (words[2] == "exec" || words[2] == "run")
	if len(words) == 0 || words[0] != "mikao" && !inDocker {
		return nil, false
	}
	// In Docker, the name of the service comes first, and for "exec" that of
	// the program follows.
	service := slices.IndexFunc(words, func(word string) bool { return word == "mikao" || word == "cli" })
	if service < 0 {
		return nil, false
	}
	args := words[service+1:]
	if inDocker && words[2] == "exec" && len(args) > 0 {
		args = args[1:]
	}
	return args, len(args) != 1 || args[0] != "$@"
}

// shellBlocks returns the code that readers are to run: blocks marked as
// "sh", and in those marked as "console" what follows a prompt.
func shellBlocks(markdown string) []string {
	var blocks []string
	var block strings.Builder
	kind := ""
	for line := range strings.Lines(markdown) {
		fence, isFence := strings.CutPrefix(strings.TrimSpace(line), "```")
		switch {
		case isFence && kind == "":
			kind = fence + " "
		case isFence:
			if block.Len() > 0 {
				blocks = append(blocks, block.String())
			}
			block.Reset()
			kind = ""
		case kind == "sh ":
			block.WriteString(line)
		case kind == "console ":
			if command, ok := strings.CutPrefix(line, "$ "); ok {
				block.WriteString(command)
			}
		}
	}
	return blocks
}

// shellCommands splits a script into simple commands and their words. It
// knows as much of the shell's grammar as the documentation uses. A variable
// stays as it is written, and options that depend on one, as in
// ${after:+--after "$after"}, count as given.
func shellCommands(script string) ([][]string, error) {
	var (
		commands [][]string
		words    []string
		word     strings.Builder
		inWord   bool
		target   bool // the next word is the file of a redirection
	)
	endWord := func() {
		if inWord && !target {
			words = append(words, word.String())
		}
		target = target && !inWord
		word.Reset()
		inWord = false
	}
	endCommand := func() {
		endWord()
		for len(words) > 0 && (isKeyword(words[0]) || strings.HasSuffix(words[0], "=")) {
			words = words[1:]
		}
		if len(words) > 0 {
			commands = append(commands, words)
		}
		words = nil
	}
	for i := 0; i < len(script); i++ {
		rest := script[i:]
		switch c := script[i]; {
		case strings.HasPrefix(rest, "\\\n"):
			i++
		case c == '\'' || c == '"':
			length := strings.IndexByte(rest[1:], c)
			if length < 0 {
				return nil, errors.New("a quote is not closed")
			}
			quoted := rest[1 : 1+length]
			if c == '"' && strings.Contains(quoted, "$(") || c == '"' && strings.HasSuffix(quoted, `\`) {
				return nil, fmt.Errorf("%q is more than this test understands", quoted)
			}
			word.WriteString(quoted)
			inWord = true
			i += length + 1
		case strings.HasPrefix(rest, "${"):
			length := strings.IndexByte(rest, '}')
			if length < 0 {
				return nil, errors.New("a variable is not closed")
			}
			if _, given, ok := strings.Cut(rest[:length], ":+"); ok {
				inner, err := shellCommands(given)
				if err != nil || len(inner) != 1 {
					return nil, errors.Join(errors.New("cannot read "+rest[:length+1]), err)
				}
				words = append(words, inner[0]...)
			} else {
				word.WriteString(rest[:length+1])
				inWord = true
			}
			i += length
		case c == '#' && !inWord:
			i += strings.IndexByte(rest+"\n", '\n') - 1
		case c == '<' || c == '>':
			if strings.HasPrefix(rest, "<(") || strings.HasPrefix(rest, "<<") {
				if rest[1] == '<' {
					return nil, errors.New("this test does not understand <<")
				}
				endCommand()
				continue
			}
			if inWord && strings.Trim(word.String(), "0123456789") == "" {
				word.Reset() // It is the number of the stream.
				inWord = false
			}
			endWord()
			target = true
		case strings.IndexByte(" \t", c) >= 0:
			endWord()
		case strings.HasPrefix(rest, "()"): // The word is the name of a function.
			word.Reset()
			inWord = false
			i++
		case strings.IndexByte("\n;|&()", c) >= 0:
			if c == '&' && target { // 2>&1
				continue
			}
			endCommand()
			target = false
		case strings.HasPrefix(rest, "$("):
			endCommand()
			i++
		default:
			word.WriteByte(c)
			inWord = true
		}
	}
	endCommand()
	return commands, nil
}

func isKeyword(word string) bool {
	switch word {
	case "if", "then", "elif", "else", "while", "until", "do", "!", "{":
		return true
	}
	return false
}

func TestShellCommands(t *testing.T) {
	const script = `# mikao comment
mikao() (docker compose exec ${pipe:+-T} -e A="$B" mikao mikao "$@")
docker compose run --rm cli user list; docker compose restart mikao
page=$(mikao timeline home ${after:+--after "$after"} \
    --limit 2) || exit
mikao note post 'a | b' >out 2>&1 <in; x=1; if ! mikao version; then
. <(mikao completion bash)
mikao note react 1 "$x" | while read -r a; do echo $a; done
case $x in
2|3) echo "mikao" ;;
esac`
	commands, err := shellCommands(script)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, words := range commands {
		if args, ok := mikaoArguments(words); ok {
			got = append(got, fmt.Sprintf("%q", args))
		}
	}
	want := []string{
		`["user" "list"]`,
		`["timeline" "home" "--after" "$after" "--limit" "2"]`,
		`["note" "post" "a | b"]`,
		`["version"]`,
		`["completion" "bash"]`,
		`["note" "react" "1" "$x"]`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	for _, bad := range []string{"mikao 'x", "mikao ${x", `mikao "$(mikao version)"`, "mikao <<END"} {
		if _, err := shellCommands(bad); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestCheckArguments(t *testing.T) {
	for _, test := range []struct {
		args string
		ok   bool
	}{
		{"user list", true},
		{"note post - --account a@b", true},
		{"note post --help", true},
		{"completion bash", true},
		{"", false},
		{"nothing", false},
		{"note nothing", false},
		{"user list --nothing", false},
		{"user list more", false},
		{"note post hello", false},
		{"note react 1 --account a@b", false},
		{"timeline home --limit many --account a@b", false},
		{"timeline home --follow --limit 3 --account a@b", false},
	} {
		if err := checkArguments(strings.Fields(test.args)); (err == nil) != test.ok {
			t.Errorf("mikao %s: %v", test.args, err)
		}
	}
}
