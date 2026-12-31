package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/richtext"
	"mikao/internal/service"
	"mikao/internal/web/pagedata"
)

// These tests compare docs/api with the code. The documents are written by
// hand, since the comments in the code are for others than their readers.
// What the tests rely on is how the documents are written:
//
//   - An operation has its method and path as heading, in backticks, and a
//     type its name. What belongs to one follows, up to the next heading.
//   - The first column of a table has the names of fields or error codes,
//     in backticks.
//   - A paragraph that begins with "Answers" links to the types of answers.
//   - Examples are blocks of the language "http".

const docsAPI = "../../docs/api"

// section is a part of a document that begins with a heading.
type section struct {
	name string // the heading without backticks
	text string
}

func documentSections(t *testing.T) []section {
	t.Helper()
	files, err := filepath.Glob(docsAPI + "/*.md")
	if err != nil || len(files) == 0 {
		t.Fatalf("no documents: %v", err)
	}
	var sections []section
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		inBlock := false
		for line := range strings.Lines(string(content)) {
			if strings.HasPrefix(line, "```") {
				inBlock = !inBlock
			}
			if marks, name, found := strings.Cut(line, " "); found && !inBlock && marks != "" && strings.Trim(marks, "#") == "" {
				sections = append(sections, section{name: strings.Trim(strings.TrimSpace(name), "`")})
			}
			sections[len(sections)-1].text += line
		}
	}
	return sections
}

var operationName = regexp.MustCompile(`^(GET|POST|PUT|DELETE) /api/v1/`)

// documentedOperations returns the sections of operations by their names.
func documentedOperations(t *testing.T) map[string]section {
	t.Helper()
	operations := map[string]section{}
	for _, s := range documentSections(t) {
		if !operationName.MatchString(s.name) {
			continue
		}
		if _, twice := operations[s.name]; twice {
			t.Errorf("%s is documented twice", s.name)
		}
		operations[s.name] = s
	}
	return operations
}

// tableRows returns the cells of the tables whose first column has this
// name.
func tableRows(text, first string) (rows [][]string) {
	header := ""
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			header = ""
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		for i := range cells {
			cells[i] = strings.TrimSpace(cells[i])
		}
		switch {
		case header == "":
			header = cells[0]
		case first == header && strings.Trim(cells[0], "-") != "":
			rows = append(rows, cells)
		}
	}
	return rows
}

// differences says what a document lacks and what it should not have.
func differences(documented, actual []string) (found []string) {
	for _, name := range actual {
		if !slices.Contains(documented, name) {
			found = append(found, "not documented: "+name)
		}
	}
	for i, name := range documented {
		if !slices.Contains(actual, name) {
			found = append(found, "documented but gone: "+name)
		} else if slices.Contains(documented[:i], name) {
			found = append(found, "documented twice: "+name)
		}
	}
	return found
}

func compare(t *testing.T, what string, documented, actual []string) {
	t.Helper()
	for _, difference := range differences(documented, actual) {
		t.Errorf("docs/api: %s: %s", what, difference)
	}
}

func TestDifferences(t *testing.T) {
	got := differences([]string{"a", "b", "b", "c"}, []string{"b", "c", "d"})
	if want := []string{"not documented: d", "documented but gone: a", "documented twice: b"}; !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

// apiRoutes returns the operations and the paths of the pages.
func apiRoutes(t *testing.T, h http.Handler) (operations, paths []string) {
	t.Helper()
	err := chi.Walk(h.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		switch path, isPage := strings.CutPrefix(route, pagesAPI); {
		case route == "/api/*" || !strings.HasPrefix(route, "/api/"): // The first is for what does not exist.
		case isPage:
			paths = append(paths, path)
		default:
			operations = append(operations, method+" "+route)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return operations, paths
}

const pageOperation = "GET " + pagesAPI + "/{path}"

func TestRoutesAreDocumented(t *testing.T) {
	h, err := Handler(Options{Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	operations, paths := apiRoutes(t, h)
	compare(t, "operations", slices.Collect(maps.Keys(documentedOperations(t))), append(operations, pageOperation))

	var documented []string
	for _, s := range documentSections(t) {
		for _, row := range tableRows(s.text, "Path") {
			documented = append(documented, strings.Trim(row[0], "`"))
		}
	}
	compare(t, "paths of pages", documented, paths)
}

func TestErrorsAreDocumented(t *testing.T) {
	var actual []string
	add := func(status int, code string) {
		if text := fmt.Sprintf("%s %d", code, status); !slices.Contains(actual, text) {
			actual = append(actual, text)
		}
	}
	for _, e := range apiErrors {
		add(e.status, e.code)
	}
	// Those that describe makes itself.
	for _, err := range []error{&service.InputError{}, &service.FilesExpireError{}, &throttledError{}, &redirectError{}, errors.New("unknown")} {
		status, detail, _ := describe(err)
		add(status, detail.Code)
	}
	source, err := os.ReadFile("api.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, code := range regexp.MustCompile(`Code: +"(\w+)"`).FindAllSubmatch(source, -1) {
		if !slices.ContainsFunc(actual, func(known string) bool { return strings.HasPrefix(known, string(code[1])+" ") }) {
			t.Errorf("this test does not know when describe answers %s", code[1])
		}
	}

	var documented []string
	for _, s := range documentSections(t) {
		for _, row := range tableRows(s.text, "Code") {
			if _, err := strconv.Atoi(row[1]); err == nil {
				documented = append(documented, strings.Trim(row[0], "`")+" "+row[1])
			}
		}
	}
	compare(t, "error codes", documented, actual)
}

// documentedTypes has the types of answers and of the data of pages, by what
// the documents call them. Those inside them have their own names.
var documentedTypes = map[string]any{
	"RecoveryCodesLeft": recoveryCodesLeft{}, "AppSecret": appSecret{}, "RecoveryCodes": recoveryCodes{},
	"NewServer": newServer{}, "MiAuthPage": miAuthPage{},
	"Connection": apitypes.Connection{}, "ReplacedKey": apitypes.ReplacedKey{}, "RemovedConnection": apitypes.RemovedConnection{},
	"NotePage": apitypes.NotePage{}, "Replies": apitypes.Replies{}, "Thread": apitypes.Thread{},
	"Composer": apitypes.Composer{}, "MisskeyUser": apitypes.MisskeyUser{}, "EmojiList": apitypes.EmojiList{}, "RecentEmojis": apitypes.RecentEmojis{}, "Suggestions": apitypes.Suggestions{}, "Hashtags": apitypes.Hashtags{},
	"Post": service.Post{}, "Posted": apitypes.Posted{}, "ChangedNote": apitypes.ChangedNote{}, "NoteFile": apitypes.NoteFile{},
	"ScheduledPost": apitypes.ScheduledPost{}, "ScheduledPosts": apitypes.ScheduledPosts{},
	"CrossPostResults": apitypes.CrossPostResults{}, "AccountSet": apitypes.AccountSet{}, "NoteCopies": apitypes.NoteCopies{}, "Deletions": apitypes.Deletions{}, "AccountSets": apitypes.AccountSets{},
	"page of UserReaction": apitypes.Page[apitypes.UserReaction]{},
	"page of ListedUser":   apitypes.Page[apitypes.ListedUser]{}, "FollowChange": apitypes.FollowChange{}, "UserPhotos": apitypes.UserPhotos{},
	"page of FollowRequest": apitypes.Page[apitypes.FollowRequest]{},
	"NotificationPage":      apitypes.NotificationPage{}, "ReadMark": apitypes.ReadMark{}, "UnreadCounts": apitypes.UnreadCounts{},
	"page of User": apitypes.Page[apitypes.User]{}, "User": apitypes.User{}, "UserWithPassword": apitypes.UserWithPassword{},
	"UnrevokedAccounts": unrevokedAccounts{}, "RemovedManagedConnection": removedConnection{},
	"page of AuditEntry": apitypes.Page[apitypes.AuditEntry]{},
	"StreamRequest":      apitypes.StreamRequest{}, "StreamMessage": apitypes.StreamMessage{},
	"ColumnLayout": service.ColumnLayout{},
	"View":         pagedata.View{}, "PageData": pagedata.Page{},
}

// jsonField is a field of a struct as it is in JSON.
type jsonField struct {
	name, typ string
	values    []string // if there is only a choice of them
}

// typeNames has the names of the types in documentedTypes, and collects
// those inside them.
type typeNames map[reflect.Type]string

// fields returns the fields that a type itself has, and what it embeds.
func (names typeNames) fields(t *testing.T, of reflect.Type) (fields []jsonField, embedded []string) {
	t.Helper()
	for f := range of.Fields() {
		if f.Anonymous {
			embedded = append(embedded, names.of(t, f.Type))
			continue
		}
		name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" {
			t.Errorf("%v.%s has no name for JSON", of, f.Name)
		}
		field := jsonField{name: name, typ: names.of(t, f.Type)}
		if options != "" {
			field.typ += ", optional"
		}
		if one := reflect.Zero(elementOf(f.Type)); one.Kind() == reflect.String {
			if v, ok := one.Interface().(interface{ Values() []string }); ok {
				field.values = v.Values()
			}
		}
		fields = append(fields, field)
	}
	return fields, embedded
}

func elementOf(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		return t.Elem()
	}
	return t
}

// of returns what the documents call a type.
func (names typeNames) of(t *testing.T, of reflect.Type) string {
	t.Helper()
	if of == reflect.TypeFor[time.Time]() {
		return "time"
	}
	if generic, argument, ok := strings.Cut(of.Name(), "["); ok && generic == "Page" {
		return "page of " + strings.TrimSuffix(argument[strings.LastIndex(argument, ".")+1:], "]")
	}
	switch of.Kind() {
	case reflect.String:
		return "string"
	case reflect.Bool:
		return "boolean"
	case reflect.Int, reflect.Int64:
		return "number"
	case reflect.Interface:
		return "object"
	case reflect.Pointer:
		return names.of(t, of.Elem()) + " or null"
	case reflect.Slice:
		return "list of " + names.of(t, of.Elem())
	case reflect.Map:
		return "map of " + names.of(t, of.Elem())
	case reflect.Struct:
		if names[of] == "" {
			names[of] = of.Name()
			names.fields(t, of) // for the types inside it
		}
		return names[of]
	}
	t.Errorf("there is no name for %v in the documents", of)
	return ""
}

var (
	link   = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	quoted = regexp.MustCompile("`([^`]+)`")
	oneOf  = regexp.MustCompile("One of ((?:`[^`]+`(?:, | and )?)+)")
)

func quotedIn(text string) (names []string) {
	for _, match := range quoted.FindAllStringSubmatch(text, -1) {
		names = append(names, match[1])
	}
	return names
}

func TestTypesAreDocumented(t *testing.T) {
	names := typeNames{}
	for name, value := range documentedTypes {
		if !strings.HasPrefix(name, "page of ") {
			names[reflect.TypeOf(value)] = name
		}
	}
	for _, value := range documentedTypes {
		for f := range reflect.TypeOf(value).Fields() {
			names.of(t, f.Type)
		}
	}
	for _, page := range pagedata.Pages {
		for f := range reflect.TypeOf(page).Fields() {
			names.of(t, f.Type)
		}
	}

	documented := map[string]section{}
	for _, s := range documentSections(t) {
		if len(tableRows(s.text, "Field")) > 0 && !operationName.MatchString(s.name) {
			documented[s.name] = s
		}
	}
	// Page is generic, so names has it only with its items.
	compare(t, "types", slices.Collect(maps.Keys(documented)), append(slices.Collect(maps.Values(names)), "Page"))

	for of, name := range names {
		text := documented[name].text
		rows := map[string][]string{}
		var written, actual []string
		for _, row := range tableRows(text, "Field") {
			field := strings.Trim(row[0], "`")
			written, rows[field] = append(written, field), row
		}
		fields, embedded := names.fields(t, of)
		for _, field := range fields {
			actual = append(actual, field.name)
			row := rows[field.name]
			if row == nil {
				continue
			}
			if got := link.ReplaceAllString(row[1], "$1"); got != field.typ {
				t.Errorf("docs/api: %s.%s has the type %q, not %q", name, field.name, field.typ, got)
			}
			if field.values != nil {
				compare(t, name+"."+field.name, quotedIn(oneOf.FindString(row[2])), field.values)
			}
		}
		compare(t, "fields of "+name, written, actual)
		for _, other := range embedded {
			if !strings.Contains(text, "["+other+"](") {
				t.Errorf("docs/api: %s does not say that it has the fields of %s", name, other)
			}
		}
	}
}

func TestPagesAreDocumented(t *testing.T) {
	var written, actual []string
	fields := map[string][]string{}
	for _, s := range documentSections(t) {
		for _, row := range tableRows(s.text, "Page") {
			name := strings.Trim(row[0], "`")
			written, fields[name] = append(written, name), quotedIn(row[1])
		}
	}
	for _, page := range pagedata.Pages {
		name := page.PageName()
		actual = append(actual, name)
		var of []string
		for f := range reflect.TypeOf(page).Fields() {
			of = append(of, f.Tag.Get("json"))
		}
		compare(t, "data of the page "+name, fields[name], of)
	}
	compare(t, "pages", written, actual)
}

func TestStreamIsDocumented(t *testing.T) {
	var codes, types []string
	for _, s := range documentSections(t) {
		for _, row := range tableRows(s.text, "Code") {
			if code := strings.Trim(row[0], "`"); strings.HasPrefix(code, "4") {
				codes = append(codes, code)
			}
		}
		for _, row := range tableRows(s.text, "Type") {
			types = append(types, strings.Trim(row[0], "`"))
		}
	}
	var actual []string
	for _, code := range []websocket.StatusCode{closeLoggedOut, closeUnusable, closeTooMany, closeAgain} {
		actual = append(actual, strconv.Itoa(int(code)))
	}
	compare(t, "codes that close a stream", codes, actual)
	compare(t, "messages of a stream", types, apitypes.StreamAlive.Values())
}

// The bodies of requests have no named types. So this asks each operation
// for the fields that it knows: it refuses a value of a wrong type for these,
// and ignores all others. No field may be a number with a fraction.
func TestRequestsAreDocumented(t *testing.T) {
	s := newConnectedSite(t)
	s.add("root", authz.Superadmin)
	root, err := s.service.FindUser(t.Context(), service.AsCommandLine("test"), "root")
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.connect(root, s.server, "ali")

	documented := documentedOperations(t)
	candidates := map[string]bool{}
	sources, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range sources {
		source, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range regexp.MustCompile(`json:"(\w+)`).FindAllSubmatch(source, -1) {
			candidates[string(tag[1])] = true
		}
	}
	for _, operation := range documented {
		for _, row := range tableRows(operation.text, "Field") {
			candidates[strings.Trim(row[0], "`")] = true
		}
	}

	operations, _ := apiRoutes(t, s.Handler)
	for i, operation := range operations {
		method, route, _ := strings.Cut(operation, " ")
		// One operation may end the session, and another one use up the
		// attempts of an address.
		b := s.browser()
		b.address = fmt.Sprintf("192.0.2.%d:1234", i+1)
		b.loginAs("root")
		path := strings.NewReplacer("{account}", c.Address(), "{id}", uuid.New().String(), "{name}", "none").Replace(route)
		refused := func(body string) bool {
			return strings.Contains(b.send(method, path, body).Body.String(), `"code":"malformed"`)
		}
		var known []string
		// No DELETE reads a body, as a proxy may drop it, and some of them
		// would remove what the others need.
		if method != http.MethodDelete && refused("{") {
			for name := range candidates {
				if refused(`{"` + name + `": 1.5}`) {
					known = append(known, name)
				}
			}
		}
		var written []string
		for _, row := range tableRows(documented[operation].text, "Field") {
			written = append(written, strings.Trim(row[0], "`"))
		}
		compare(t, "body of "+operation, written, known)
	}
}

var (
	answers  = regexp.MustCompile("(?s)\n(Answers `.*?)\n\n")
	statuses = regexp.MustCompile("`(\\d{3})`")
	answered = regexp.MustCompile(`(page of )?\[(\w+)\]\(`)
	example  = regexp.MustCompile("(?s)```http\n(.*?)\n```\n\n```http\n(\\d{3}) [^\n]*\n(.*?)```")
)

// Every operation has an example, which has the fields of its types and no
// others.
func TestExamplesFit(t *testing.T) {
	for name, operation := range documentedOperations(t) {
		if strings.HasSuffix(name, "/stream") {
			continue // It answers nothing else than errors by HTTP.
		}
		if strings.Contains(name, "/timelines/") && !strings.HasSuffix(name, "/global") {
			continue // They are described together with the last one.
		}
		found := example.FindAllStringSubmatch(operation.text, -1)
		answer := answers.FindStringSubmatch(operation.text + "\n\n")
		if len(found) == 0 || answer == nil {
			t.Errorf("docs/api: %s has no example, or does not say what it answers", name)
			continue
		}
		method, route, _ := strings.Cut(name, " ")
		path := regexp.MustCompile(`\\\{path\\\}|\\\{\w+\\\}`).ReplaceAllString(regexp.QuoteMeta(route), `[^ ?]*`)
		line := regexp.MustCompile("^" + method + " " + path + `(\?[^ ]*)?(\n|$)`)
		for _, match := range found {
			request, status, body := match[1], match[2], strings.TrimSpace(match[3])
			if !line.MatchString(request) {
				t.Errorf("docs/api: %s: the example asks for %q", name, request)
			}
			checkExampleRequest(t, operation, request)
			var sent struct{ Error *errorDetail }
			if status >= "400" {
				if json.Unmarshal([]byte(body), &sent) != nil || sent.Error == nil || sent.Error.Code == "" {
					t.Errorf("docs/api: %s: the example has no error: %s", name, body)
				}
				continue
			}
			if !slices.ContainsFunc(statuses.FindAllStringSubmatch(answer[1], -1), func(s []string) bool { return s[1] == status }) {
				t.Errorf("docs/api: %s: the example has the status %s", name, status)
			}
			if status == "204" && body == "" {
				continue
			}
			fits := false
			for _, of := range answered.FindAllStringSubmatch(answer[1], -1) {
				value, known := documentedTypes[of[1]+of[2]]
				fits = fits || known && hasFieldsOf(value, body)
			}
			if !fits {
				t.Errorf("docs/api: %s: the example does not have the fields of the types: %s", name, body)
			}
		}
	}
}

func checkExampleRequest(t *testing.T, operation section, request string) {
	t.Helper()
	_, body, _ := strings.Cut(request, "\n\n")
	var sent map[string]json.RawMessage
	if json.Unmarshal([]byte(body), &sent) != nil {
		return // It has none, or a file.
	}
	for _, row := range tableRows(operation.text, "Field") {
		delete(sent, strings.Trim(row[0], "`"))
	}
	for name := range sent {
		t.Errorf("docs/api: %s: the example sends the unknown field %s", operation.name, name)
	}
}

// hasFieldsOf reports whether JSON has all fields that a value of this type
// has, and no others.
func hasFieldsOf(value any, text string) bool {
	if _, ok := value.(pagedata.View); ok {
		// Its data can be that of any page.
		value = struct {
			Theme    pagedata.Theme     `json:"theme"`
			User     *pagedata.Reader   `json:"user"`
			Page     any                `json:"page"`
			Account  *pagedata.Account  `json:"account"`
			Accounts []pagedata.Account `json:"accounts"`
		}{}
	}
	read := reflect.New(reflect.TypeOf(value))
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if decoder.Decode(read.Interface()) != nil {
		return false
	}
	again, err := json.Marshal(read.Interface())
	if err != nil {
		return false
	}
	var compact bytes.Buffer
	return json.Compact(&compact, []byte(text)) == nil && sameJSON(compact.Bytes(), again)
}

func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

func TestHasFieldsOf(t *testing.T) {
	for text, want := range map[string]bool{
		`{"id":"1","name":"alice"}`:        true,
		`{"id":"1"}`:                       false,
		`{"id":"1","name":"alice","x":[]}`: false,
	} {
		if got := hasFieldsOf(apitypes.Owner{}, text); got != want {
			t.Errorf("%s: got %v", text, got)
		}
	}
	if !hasFieldsOf(richtext.ContentNode{}, `{"kind":"break"}`) {
		t.Error("an optional field was missed")
	}
}
