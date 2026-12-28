package api_test

import (
	"encoding/json"
	"testing"
	"time"
	"uuid"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

const id = "0198c5a0-0000-7000-8000-000000000001"

var at = time.Date(2026, 12, 28, 19, 30, 0, 0, time.FixedZone("", 7*60*60))

// Scripts rely on this text.
func TestJSON(t *testing.T) {
	t.Parallel()
	parsed := uuid.MustParse(id)
	user := service.User{
		ID: parsed, Name: "alice", Role: authz.Admin, Disabled: true, CreatedAt: at, TOTP: true, SessionGeneration: 7,
	}
	const userJSON = `{"id":"` + id + `","name":"alice","role":"admin","disabled":true,"createdAt":"2026-12-28T12:30:00Z","totp":true}`
	for name, test := range map[string]struct {
		value any
		want  string
	}{
		"user": {api.NewUser(user), userJSON},
		"entry of a user": {
			api.NewAuditEntry(service.AuditEntry{
				ID: parsed, At: at, ActorKind: service.KindUser, ActorID: &parsed, ActorName: "root",
				Action: service.ActionUserRename, SubjectID: &parsed, SubjectName: "alice",
				Details: service.Details{"from": "al", "to": "alice"},
			}),
			`{"id":"` + id + `","at":"2026-12-28T12:30:00Z","actor":{"kind":"user","id":"` + id + `","name":"root"},` +
				`"action":"user.rename","subject":{"id":"` + id + `","name":"alice"},"details":{"from":"al","to":"alice"}}`,
		},
		"entry without ids and details": {
			api.NewAuditEntry(service.AuditEntry{
				ID: parsed, At: at, ActorKind: service.KindCommandLine, ActorName: "root",
				Action: service.ActionSettingChange, SubjectName: "new-connections",
			}),
			`{"id":"` + id + `","at":"2026-12-28T12:30:00Z","actor":{"kind":"command_line","id":null,"name":"root"},` +
				`"action":"setting.change","subject":{"id":null,"name":"new-connections"},"details":{}}`,
		},
		"connection": {
			api.NewConnection(service.Connection{
				ID: parsed, OwnerID: parsed, OwnerName: "alice", Software: service.SoftwareMisskey, Origin: "https://misskey.example.com:8443",
				Host: "misskey.example.com:8443", RemoteID: "a1", Username: "ali", DisplayName: "Ali",
				AvatarURL:   "https://misskey.example.com/a.png",
				Permissions: misskey.KeyPermissions{Granted: []misskey.Permission{"read:account"}},
				State:       service.StateDisabled, DisabledBy: service.PartyOwner, CreatedAt: at, CheckedAt: at,
			}),
			`{"id":"` + id + `","owner":{"id":"` + id + `","name":"alice"},"software":"misskey","account":"ali@misskey.example.com:8443",` +
				`"server":"https://misskey.example.com:8443","host":"misskey.example.com:8443","userId":"a1","username":"ali",` +
				`"displayName":"Ali","avatarUrl":"https://misskey.example.com/a.png","state":"disabled","disabledBy":"owner",` +
				`"permissions":{"granted":["read:account"],"missing":[],"unknown":[]},` +
				`"createdAt":"2026-12-28T12:30:00Z","checkedAt":"2026-12-28T12:30:00Z"}`,
		},
		"encryption key": {
			api.NewEncryptionKey(service.EncryptionKey{ID: "k", Current: true, InFile: true, Connections: 2, Usable: 1, TOTPUsers: 3, Apps: 4}),
			`{"id":"k","current":true,"inFile":true,"connections":2,"usable":1,"totpUsers":3,"applications":4}`,
		},
		"page": {
			api.NewPage(service.Page[service.User]{Items: []service.User{user}, Next: "alice"}, api.NewUser),
			`{"items":[` + userJSON + `],"next":"alice"}`,
		},
		"setting that is a switch": {
			api.NewSetting(service.Setting{
				Name: "open", Kind: service.SettingSwitch, Title: "Open", Description: "About.", Default: "true", Value: "false",
			}),
			`{"name":"open","kind":"switch","value":false,"default":true,"description":"About."}`,
		},
		"setting that is a number": {
			api.NewSetting(service.Setting{Name: "most", Kind: service.SettingNumber, Default: "20", Value: "3"}),
			`{"name":"most","kind":"number","value":3,"default":20,"description":""}`,
		},
		"settings": {
			api.NewSettings([]service.Setting{{Name: "hosts", Kind: service.SettingServers, Default: "any", Value: "https://a.example https://b.example"}}),
			`{"items":[{"name":"hosts","kind":"servers","value":["https://a.example","https://b.example"],"default":[],"description":""}]}`,
		},
		"change of a setting": {
			api.NewSettingChange(service.SettingChange{
				Setting:  service.Setting{Name: "hosts", Kind: service.SettingServers, Default: "any", Value: "https://a.example"},
				Previous: "any",
			}),
			`{"name":"hosts","kind":"servers","value":["https://a.example"],"default":[],"description":"","previous":[]}`,
		},
		"change of a setting that was not readable": {
			api.NewSettingChange(service.SettingChange{
				Setting: service.Setting{Name: "open", Kind: service.SettingSwitch, Default: "true", Value: "true"},
			}),
			`{"name":"open","kind":"switch","value":true,"default":true,"description":"","previous":null}`,
		},
		"last page": {
			api.NewPage(service.Page[service.User]{}, api.NewUser), `{"items":[],"next":null}`,
		},
	} {
		got, err := json.Marshal(test.value)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != test.want {
			t.Errorf("%s:\ngot  %s\nwant %s", name, got, test.want)
		}
	}
}
