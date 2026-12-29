package main

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/user"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/config"
)

// These tests compare docs/admin/ with the sources, so that nothing is
// missing there, and nothing is left that is gone.

const (
	top        = "../../"
	production = top + "deploy/production/"
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

// table returns the rows of the first table below a heading, by their first
// cell, and each row by its column. Cells lose the marks of code, and "none"
// is empty.
func table(t *testing.T, path, heading string) map[string]map[string]string {
	t.Helper()
	_, section, found := strings.Cut(readFile(t, path), "\n"+heading+"\n")
	if !found {
		t.Fatalf("%s has no %q", path, heading)
	}
	var columns []string
	rows := map[string]map[string]string{}
	for line := range strings.Lines(section) {
		if !strings.HasPrefix(line, "|") {
			if columns != nil {
				break
			}
			if strings.HasPrefix(line, "## ") {
				break
			}
			continue
		}
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		for i, cell := range cells {
			cells[i] = strings.ReplaceAll(strings.TrimSpace(cell), "`", "")
			if cells[i] == "none" {
				cells[i] = ""
			}
		}
		switch {
		case columns == nil:
			columns = cells
		case strings.HasPrefix(cells[0], "--"):
		case len(cells) != len(columns) || rows[cells[0]] != nil:
			t.Errorf("%s: malformed or double row %q", path, line)
		default:
			row := map[string]string{}
			for i, column := range columns {
				row[column] = cells[i]
			}
			rows[cells[0]] = row
		}
	}
	if len(rows) == 0 {
		t.Fatalf("%s has no table below %q", path, heading)
	}
	return rows
}

// compare fails unless the table has a row for each name, and no other.
func compare[A, B any](t *testing.T, what string, documented map[string]A, exist map[string]B) {
	t.Helper()
	for _, name := range slices.Sorted(maps.Keys(exist)) {
		if _, ok := documented[name]; !ok {
			t.Errorf("%s: %s is not documented", what, name)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(documented)) {
		if _, ok := exist[name]; !ok {
			t.Errorf("%s: %s is documented, but does not exist", what, name)
		}
	}
}

const configuration = top + "docs/admin/configuration.md"

func TestVariablesAreDocumented(t *testing.T) {
	documented := table(t, configuration, "## Variables of mikao")

	// What the configuration and commands ask for.
	read := map[string]bool{}
	record := func(name string) string {
		read[name] = true
		if name == "MIKAO_DATABASE_URL" {
			return "postgres://db/mikao"
		}
		return ""
	}
	cfg, err := config.Load(record)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := osUser(0, user.LookupId, record); err != nil {
		t.Fatal(err)
	}
	// Whatever asks for a variable by itself would not be recorded.
	direct := regexp.MustCompile(`os\.(?:Getenv|LookupEnv)\("(\w+)"\)|os\.(?:Environ|LookupEnv|ExpandEnv)\b`)
	eachFile(t, []string{top + "cmd/mikao", top + "internal", top + "web"}, ".go", func(path, content string) {
		if strings.HasSuffix(path, "_test.go") || strings.Contains(path, "test/") {
			return
		}
		for _, found := range direct.FindAllStringSubmatch(content, -1) {
			if found[1] == "" {
				t.Errorf("%s: %s hides which variables are read", path, found[0])
				continue
			}
			read[found[1]] = true
		}
	})
	compare(t, "variables of mikao", documented, read)

	defaults := map[string]string{
		"MIKAO_LISTEN":    cfg.Listen,
		"MIKAO_LOG_LEVEL": strings.ToLower(cfg.LogLevel.String()),
	}
	for name, row := range documented {
		if row["Default"] != defaults[name] {
			t.Errorf("%s: the default is %q, not %q", name, defaults[name], row["Default"])
		}
	}
	cfg.Listen, cfg.LogLevel, cfg.Database.URL = "", 0, ""
	if !reflect.DeepEqual(cfg, config.Config{}) {
		t.Errorf("another variable has a default, which this test has to compare: %+v", cfg)
	}

	// What the Compose files give to mikao.
	set := regexp.MustCompile(`(?m)^ +(MIKAO_\w+): (.+)$`)
	given := map[string]string{}
	for _, found := range set.FindAllStringSubmatch(readFile(t, production+"compose.yaml"), -1) {
		value := strings.Trim(found[2], `"`)
		// The table shows a variable without what happens if it is missing.
		value = interpolated.ReplaceAllString(value, "${$1}")
		if before, ok := given[found[1]]; ok && before != value {
			t.Errorf("compose.yaml has two values for %s", found[1])
		}
		given[found[1]] = value
	}
	given["MIKAO_TRUSTED_PROXIES"] = "the address of the proxy" // Differs between the two entrances.
	for name, row := range documented {
		want := given[name]
		if want == "" {
			want = "not set"
		}
		if name == "MIKAO_DEV_MISSKEY_HOSTS" {
			want += "; **development only**"
		}
		if row["Production"] != want {
			t.Errorf("%s: production has %q, not %q", name, want, row["Production"])
		}
	}
	for name := range given {
		if documented[name] == nil {
			t.Errorf("the Compose files set %s, which mikao does not read", name)
		}
	}
}

func eachFile(t *testing.T, dirs []string, extension string, visit func(path, content string)) {
	t.Helper()
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && entry.Name() == "node_modules" {
				return filepath.SkipDir
			}
			if !entry.IsDir() && strings.HasPrefix(filepath.Ext(path), extension) {
				visit(path, readFile(t, path))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestRendererVariablesAreDocumented(t *testing.T) {
	documented := table(t, configuration, "## Variables of the renderer")
	read := map[string]string{}
	access := regexp.MustCompile(`process\.env\b(?:\.(\w+)(?: \?\? "?([^"),]*))?)?`)
	eachFile(t, []string{top + "web/src"}, ".ts", func(path, content string) {
		for _, found := range access.FindAllStringSubmatch(content, -1) {
			if found[1] == "" {
				t.Errorf("%s: hides which variables are read", path)
				continue
			}
			read[found[1]] = found[2]
		}
	})
	compare(t, "variables of the renderer", documented, read)
	_, image, found := strings.Cut(readFile(t, top+"Dockerfile"), " AS renderer\n")
	if !found {
		t.Fatal("the Dockerfile has no renderer")
	}
	image, _, _ = strings.Cut(image, "\nFROM ")
	inImage := map[string]string{}
	for _, found := range regexp.MustCompile(`(?m)^ENV (\w+)=(.*)$`).FindAllStringSubmatch(image, -1) {
		inImage[found[1]] = found[2]
	}
	for name, row := range documented {
		if row["Default"] != read[name] {
			t.Errorf("%s: the default is %q, not %q", name, read[name], row["Default"])
		}
		want := inImage[name]
		if want == "" {
			want = "not set"
		}
		if row["In the image"] != want {
			t.Errorf("%s: the image has %q, not %q", name, want, row["In the image"])
		}
	}
}

// interpolated matches ${NAME}, ${NAME:-default} and ${NAME:?message}, where
// a default may have another variable in it.
var interpolated = regexp.MustCompile(`\$\{(\w+)(?::?([-?])((?:[^{}]|\$\{\w+\})*))?\}`)

// composeVariable is what Compose files say of a variable that they read.
type composeVariable struct {
	fallback string
	required bool
}

func composeVariables(t *testing.T, paths ...string) map[string]composeVariable {
	t.Helper()
	variables := map[string]composeVariable{}
	var add func(path, text string)
	add = func(path, text string) {
		matches := interpolated.FindAllStringSubmatch(text, -1)
		if len(matches) != strings.Count(text, "${")-nested(matches) {
			t.Errorf("%s: there is a variable that this test does not understand", path)
		}
		for _, found := range matches {
			v := variables[found[1]]
			switch found[2] {
			case "?":
				v.required = true
			case "-":
				if v.fallback != "" && v.fallback != found[3] {
					t.Errorf("%s: two defaults for %s", path, found[1])
				}
				v.fallback = found[3]
				if strings.Contains(found[3], "${") {
					add(path, found[3])
				}
			}
			variables[found[1]] = v
		}
	}
	comment := regexp.MustCompile(`(?m)^\s*#.*$`)
	// A build argument without a value comes from the environment.
	bare := regexp.MustCompile(`(?m)^ +([A-Z][A-Z_]+):(?: *#.*)?$`)
	for _, path := range paths {
		content := comment.ReplaceAllString(readFile(t, path), "")
		add(path, content)
		for _, found := range bare.FindAllStringSubmatch(content, -1) {
			variables[found[1]] = composeVariable{}
		}
	}
	return variables
}

// nested counts the variables within the defaults of others.
func nested(matches [][]string) (n int) {
	for _, found := range matches {
		n += strings.Count(found[3], "${")
	}
	return n
}

func TestInstallationVariablesAreDocumented(t *testing.T) {
	documented := table(t, configuration, "## The `.env` of an installation")
	read := composeVariables(t, production+"compose.yaml", production+"compose.caddy.yaml", production+"compose.port.yaml")
	// Compose itself reads these.
	read["COMPOSE_PROJECT_NAME"] = composeVariable{fallback: "that of the directory"}
	read["COMPOSE_FILE"] = composeVariable{required: true}
	compare(t, ".env of an installation", documented, read)

	_, example, _ := strings.Cut(readFile(t, production+"init.sh"), `create "$dir/.env" 600 <<-END`+"\n")
	example, _, _ = strings.Cut(example, "\n\tEND\n")
	written := map[string]bool{}
	for _, found := range regexp.MustCompile(`(?m)^\t\t(\w+)=`).FindAllStringSubmatch(example, -1) {
		written[found[1]] = true
	}
	compare(t, "written by init.sh", documentedWhere(documented, "From init.sh", "yes"), written)
	for name, row := range documented {
		if row["Default"] != read[name].fallback {
			t.Errorf("%s: the default is %q, not %q", name, read[name].fallback, row["Default"])
		}
		if (row["Required"] == "yes") != read[name].required {
			t.Errorf("%s: required is %v, not %q", name, read[name].required, row["Required"])
		}
		if read[name].required && !written[name] {
			t.Errorf("init.sh does not write %s, which is required", name)
		}
	}

	// Caddy reads what its container gets.
	caddy := readFile(t, production+"compose.caddy.yaml")
	for _, found := range regexp.MustCompile(`\{\$(\w+)`).FindAllStringSubmatch(readFile(t, production+"Caddyfile"), -1) {
		if !strings.Contains(caddy, "\n      "+found[1]+": ") {
			t.Errorf("Caddy does not get %s", found[1])
		}
	}
}

func documentedWhere(rows map[string]map[string]string, column, value string) map[string]bool {
	names := map[string]bool{}
	for name, row := range rows {
		if row[column] == value {
			names[name] = true
		}
	}
	return names
}

func TestDevelopmentVariablesAreDocumented(t *testing.T) {
	documented := table(t, configuration, "## The `.env` of the development stack")
	read := composeVariables(t, top+"compose.yaml")
	compare(t, ".env of the development stack", documented, read)
	example := map[string]string{}
	for _, found := range regexp.MustCompile(`(?m)^(\w+)=(.*)$`).FindAllStringSubmatch(readFile(t, top+".env.example"), -1) {
		example[found[1]] = found[2]
	}
	compare(t, ".env.example", documented, example)
	for name, row := range documented {
		if row["In .env.example"] != example[name] {
			t.Errorf("%s: .env.example has %q, not %q", name, example[name], row["In .env.example"])
		}
		want := read[name].fallback
		if read[name].required {
			want = "an error"
		}
		if row["Without it"] != want {
			t.Errorf("%s: without it, there is %q, not %q", name, want, row["Without it"])
		}
	}
}

func TestSystemSettingsAreDocumented(t *testing.T) {
	c := newCLI(t)
	documented := table(t, configuration, "## System settings")
	out, _ := c.run(exitOK, "", "settings", "list")
	defaults := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n")[1:] {
		fields := strings.Fields(line)
		defaults[fields[0]] = fields[2]
	}
	compare(t, "system settings", documented, defaults)
	kinds := map[string]string{}
	out, _ = c.run(exitOK, "", "settings", "list", "--json")
	for _, setting := range decode[api.Settings](t, out).Items {
		switch setting.Value.(type) {
		case bool:
			kinds[setting.Name] = "true or false"
		case []any:
			kinds[setting.Name] = "any, or a list of servers"
		}
	}
	limits := regexp.MustCompile(`^(\d+) to (\d+)$`)
	for name, row := range documented {
		if row["Default"] != defaults[name] {
			t.Errorf("%s: the default is %q, not %q", name, defaults[name], row["Default"])
		}
		allowed := row["Allowed values"]
		if kinds[name] != "" {
			if allowed != kinds[name] {
				t.Errorf("%s: allowed is %q, not %q", name, kinds[name], allowed)
			}
			continue
		}
		found := limits.FindStringSubmatch(allowed)
		if found == nil {
			t.Errorf("%s: %q does not say from which to which number", name, allowed)
			continue
		}
		lowest, _ := strconv.Atoi(found[1])
		highest, _ := strconv.Atoi(found[2])
		for value, code := range map[int]int{lowest - 1: exitUsage, lowest: exitOK, highest: exitOK, highest + 1: exitUsage} {
			c.run(code, "", "settings", "set", name, fmt.Sprint(value))
		}
	}
}

// Whoever looks a variable or setting up finds what it means.
func TestConfigurationExplainsEverything(t *testing.T) {
	names := map[string]bool{}
	for _, heading := range []string{
		"## The `.env` of an installation", "## Variables of mikao", "## Variables of the renderer", "## System settings",
	} {
		for name := range table(t, configuration, heading) {
			names[name] = true
		}
	}
	// The sections of these have both variants, and MIKAO_OPERATOR that of sudo.
	delete(names, "SUDO_USER")
	for name := range names {
		if base, ok := strings.CutSuffix(name, "_FILE"); ok && names[base] {
			delete(names, name)
			if !strings.Contains(readFile(t, configuration), "\nAlso `"+name+"`.") {
				t.Errorf("the section of %s does not name %s", base, name)
			}
		}
	}
	explained := map[string]bool{}
	for _, found := range regexp.MustCompile("(?m)^### `(.+)`$").FindAllStringSubmatch(readFile(t, configuration), -1) {
		explained[found[1]] = true
	}
	compare(t, "sections", explained, names)
}

func TestAuditActionsAreDocumented(t *testing.T) {
	exist := map[string]bool{}
	constant := regexp.MustCompile(`\bAction\w+ +(?:Action )?= "(\w+\.\w+)"`)
	eachFile(t, []string{top + "internal/service"}, ".go", func(path, content string) {
		if !strings.HasSuffix(path, "_test.go") {
			for _, found := range constant.FindAllStringSubmatch(content, -1) {
				exist[found[1]] = true
			}
		}
	})
	_, section, found := strings.Cut(readFile(t, top+"docs/admin/README.md"), "\nWhat is recorded:\n")
	if !found {
		t.Fatal("the guide does not say what is recorded")
	}
	section, _, _ = strings.Cut(section, "\n**Not recorded**")
	documented := map[string]bool{}
	for _, found := range regexp.MustCompile("`(\\w+\\.\\w+)`").FindAllStringSubmatch(section, -1) {
		documented[found[1]] = true
	}
	compare(t, "actions in the audit log", documented, exist)
}
