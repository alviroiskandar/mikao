import { noteWith } from "../samples/notes";
import type {
  Account,
  Connection,
  ManagedConnection,
  MisskeyUser,
  Notification,
  NotificationType,
  Page,
  Profile,
  Reader,
  Relation,
  User,
} from "../src/pagedata.gen";

export const reader = (name: string, ...sections: string[]): Reader => ({
  name,
  administration: sections.map((section) => ({
    path: `/admin/${section}`,
    label: section,
  })),
});

const someone: User = {
  id: "1",
  name: "carol",
  role: "user",
  disabled: false,
  createdAt: "2026-12-01T08:00:00.123Z",
};

export const accounts: Account[] = [
  {
    id: "1",
    address: "alice@misskey.example",
    displayName: "Alice <b>",
    avatarUrl: "https://media.example/alice.png",
    state: "active",
  },
  {
    id: "2",
    address: "bob@localhost:3000",
    displayName: "",
    avatarUrl: "http://localhost:3000/bob.png",
    state: "invalid",
  },
];
export const noAccounts = { account: null, accounts: [] };
const [, bob] = accounts as [Account, Account];

export const connection: Connection = {
  id: "1",
  owner: { id: "9", name: "carol" },
  account: "alice@misskey.example",
  server: "https://misskey.example",
  host: "misskey.example",
  userId: "a1",
  username: "alice",
  displayName: "Alice <b>",
  avatarUrl: "https://media.example/alice.png",
  state: "active",
  disabledBy: null,
  permissions: { granted: ["read:account"], missing: [], unknown: [] },
  createdAt: "2026-12-01T08:00:00.123Z",
  checkedAt: "2026-12-28T08:00:00Z",
};

export const managed: ManagedConnection = {
  id: "1",
  own: false,
  owner: "carol",
  account: "alice@misskey.example",
  state: "active",
  disabledBy: null,
  createdAt: "2026-12-01T08:00:00.123Z",
  checkedAt: "2026-12-28T08:00:00Z",
};

export const relation: Relation = {
  following: false,
  requested: false,
  followed: false,
  requests: false,
  blocking: false,
  blocked: false,
  muted: false,
};

export const bobOf = (host = "", id = "u2"): MisskeyUser => ({
  id,
  username: "bob",
  host,
  name: "Bob :cat:",
  avatarUrl: "https://media.example/bob.png",
  isBot: false,
  emojis: { cat: "https://media.example/cat.png" },
});

/** Makes a profile from what differs from an ordinary one. */
export const profileWith = (changes: Partial<Profile> = {}): Profile => ({
  user: bobOf(),
  acct: "bob",
  self: false,
  relation,
  description: "",
  fields: [],
  location: "",
  birthday: "",
  bannerUrl: "",
  url: "https://misskey.example/@bob",
  createdAt: "2026-12-01T08:00:00.123Z",
  locked: false,
  suspended: false,
  moved: false,
  movedTo: null,
  notesCount: 2,
  followersCount: 3,
  followingCount: 4,
  followRequests: false,
  settingsUrl: "",
  ...changes,
});

const noNotes = { items: [], next: null, newer: null };

const uma: MisskeyUser = {
  id: "u1",
  username: "uma",
  host: "remote.example",
  name: "Uma <b> :cat:",
  avatarUrl: "https://media.example/uma.png",
  isBot: false,
  emojis: { cat: "https://media.example/cat.png" },
};
const notification = (
  type: NotificationType,
  more: Partial<Notification> = {},
): Notification => ({
  id: `m-${type}`,
  createdAt: "2026-12-28T08:00:00Z",
  type,
  misskeyType: type,
  by: [],
  note: null,
  subject: "",
  text: "",
  ...more,
});
const by = [{ user: uma, reaction: "", reactionUrl: "" }];
const about = { by, note: noteWith({ text: "Hello" }) };
// The type check fails if a type is missing.
const everyType: Record<NotificationType, Notification> = {
  note: notification("note", about),
  follow: notification("follow", { by }),
  mention: notification("mention", about),
  reply: notification("reply", about),
  renote: notification("renote", { ...about, by: [...by, ...by, ...by] }),
  quote: notification("quote", about),
  reaction: notification("reaction", {
    ...about,
    by: Array.from({ length: 12 }, (_, i) => ({
      user: uma,
      reaction: i % 2 ? ":cat@.:" : "\u{1f44d}",
      reactionUrl: i % 2 ? "https://media.example/cat.png" : "",
    })),
  }),
  pollEnded: notification("pollEnded", { note: about.note }),
  scheduledNotePosted: notification("scheduledNotePosted", {
    note: about.note,
  }),
  scheduledNotePostFailed: notification("scheduledNotePostFailed"),
  receiveFollowRequest: notification("receiveFollowRequest", { by }),
  followRequestAccepted: notification("followRequestAccepted", {
    by,
    text: "Welcome\n<b>",
  }),
  roleAssigned: notification("roleAssigned", { subject: "Helper" }),
  chatRoomInvitationReceived: notification("chatRoomInvitationReceived", {
    by,
    subject: "Tea",
  }),
  achievementEarned: notification("achievementEarned", { subject: "notes1" }),
  exportCompleted: notification("exportCompleted", { subject: "note" }),
  login: notification("login"),
  createToken: notification("createToken"),
  app: notification("app", { subject: "Backup", text: "It is done." }),
  test: notification("test"),
  other: notification("other", { misskeyType: "inventedTomorrow" }),
};

/** At least one example of every page; the tests render each of them. */
const examples: { [N in Page["name"]]: Extract<Page, { name: N }>["data"][] } =
  {
    front: [{}],
    start: [{ open: true }, { open: false }],
    login: [{ next: "/" }],
    "account-settings": [
      {
        name: "alice",
        sessions: [
          {
            id: "1",
            current: true,
            address: "192.0.2.1",
            userAgent: "Mozilla/5.0 (X11; Linux x86_64) Firefox/140.0",
            createdAt: "2026-12-01T08:00:00.123Z",
            lastUsedAt: "2026-12-28T08:00:00Z",
          },
          {
            id: "2",
            current: false,
            address: "2001:db8::1",
            userAgent: "",
            createdAt: "2026-12-01T08:00:00Z",
            lastUsedAt: "2026-12-02T08:00:00Z",
          },
        ],
      },
    ],
    "system-settings": [
      {
        settings: [
          {
            name: "new-connections",
            kind: "switch",
            title: "New connections",
            description: "Whether accounts may be connected.",
            value: "true",
          },
          {
            name: "allowed-servers",
            kind: "servers",
            title: "Allowed servers",
            description: "Where accounts may be.",
            value: "https://a.example.com https://b.example.com",
          },
          {
            name: "connections-per-user",
            kind: "number",
            title: "Connections per user",
            description: "How many accounts a user may connect.",
            value: "20",
          },
        ],
      },
    ],
    "admin-users": [
      {
        users: {
          items: [
            someone,
            { ...someone, id: "2", name: "bob", role: "admin", disabled: true },
          ],
          next: "bob",
        },
        first: true,
      },
      { users: { items: [], next: null }, first: false },
    ],
    "admin-new-user": [{ roles: ["user", "admin", "superadmin"] }],
    "admin-user": [
      {
        user: someone,
        self: false,
        manage: true,
        resetPassword: true,
        roles: ["admin", "superadmin"],
      },
      {
        user: { ...someone, name: "alice", role: "superadmin" },
        self: true,
        manage: true,
        resetPassword: false,
        roles: ["user", "admin"],
      },
      {
        user: { ...someone, name: "alice", role: "admin" },
        self: true,
        manage: false,
        resetPassword: false,
        roles: [],
      },
      {
        user: { ...someone, disabled: true },
        self: false,
        manage: true,
        resetPassword: true,
        roles: [],
      },
    ],
    "admin-audit": [
      {
        entries: {
          items: [
            {
              id: "2",
              at: "2026-12-28T08:00:00.123Z",
              actor: { kind: "command_line", id: null, name: "root" },
              action: "user.change_role",
              subject: { id: "1", name: "carol" },
              details: { from: "user", to: "admin" },
            },
            {
              id: "1",
              at: "2026-12-01T08:00:00Z",
              actor: { kind: "user", id: "1", name: "carol" },
              action: "user.login",
              subject: { id: "1", name: "carol" },
              details: {},
            },
          ],
          next: "1",
        },
        first: false,
      },
      { entries: { items: [], next: null }, first: true },
    ],
    "connection-settings": [
      { connections: [], next: null, open: true, limitReached: null },
      { connections: [connection], next: null, open: true, limitReached: 1 },
      {
        connections: [
          connection,
          {
            ...connection,
            id: "2",
            account: "bob@misskey.example",
            state: "invalid",
            permissions: {
              granted: ["read:account"],
              missing: ["write:notes"],
              unknown: ["write:votes"],
            },
          },
          {
            ...connection,
            id: "3",
            account: "carol@misskey.example",
            state: "disabled",
            disabledBy: "owner",
          },
          {
            ...connection,
            id: "4",
            account: "dave@misskey.example",
            state: "disabled",
            disabledBy: "administrator",
          },
        ],
        next: "4",
        open: false,
        limitReached: null,
      },
    ],
    "miauth-return": [{ user: "alice" }, { user: "" }],
    "admin-connections": [
      { owner: null, connections: [], next: null },
      {
        owner: { id: "9", name: "carol" },
        connections: [
          managed,
          { ...managed, id: "2", own: true, state: "invalid" },
          {
            ...managed,
            id: "3",
            state: "disabled",
            disabledBy: "administrator",
          },
        ],
        next: "3",
      },
    ],
    timeline: [
      {
        name: "home",
        notes: { items: [], next: null, newer: null },
        first: true,
      },
      {
        name: "global",
        notes: {
          items: [noteWith({ text: "Hello" }), noteWith({ id: "n2", cw: "" })],
          next: "n2",
          newer: "n1",
        },
        first: false,
      },
      {
        name: "local",
        notes: { items: [], next: "n2", newer: "n1" },
        first: false,
      },
    ],
    note: [
      {
        thread: {
          note: noteWith({
            text: "Alone",
            visibility: "followers",
            reactions: [{ reaction: "👍", url: "", count: 1, mine: true }],
            hasPoll: true,
            poll: {
              multiple: false,
              expiresAt: null,
              choices: [{ text: "yes", votes: 0, mine: false }],
            },
          }),
          ancestors: [],
          replies: { items: [], next: null },
        },
        first: true,
      },
      {
        thread: {
          note: noteWith({ id: "n5", text: "In the middle" }),
          ancestors: ["n0", "n1", "n2", "n3", "n4"].map((id) =>
            noteWith({ id, text: "Before" }),
          ),
          replies: {
            items: [
              {
                note: noteWith({ id: "n6", repliesCount: 2 }),
                replies: {
                  items: [
                    { note: noteWith({ id: "n7" }), replies: null },
                    {
                      note: noteWith({ id: "n8", repliesCount: 1 }),
                      replies: null,
                    },
                  ],
                  next: "n8",
                },
              },
              { note: noteWith({ id: "n9" }), replies: null },
            ],
            next: "n9",
          },
        },
        first: false,
      },
    ],
    "user-profile": [
      {
        profile: profileWith(),
        notes: { items: [noteWith({ text: "Hi" })], next: "n1", newer: "n1" },
        withReplies: false,
        first: true,
      },
      {
        profile: profileWith({
          user: { ...bobOf("remote.example"), isBot: true },
          acct: "bob@remote.example",
          relation: Object.fromEntries(
            Object.keys(relation).map((name) => [name, true]),
          ) as unknown as Relation,
          description: "**Hello** :cat: https://bob.example $[spin a]",
          fields: Array.from({ length: 18 }, (_, i) => ({
            name: `field ${i} :cat:`,
            value: "[site](https://bob.example)\n".repeat(20),
          })),
          location: "Here <b>",
          birthday: "2000-02-29",
          bannerUrl: "https://media.example/banner.png",
          locked: true,
          suspended: true,
          moved: true,
          movedTo: bobOf("new.example", "u3"),
          followersCount: null,
          followingCount: null,
        }),
        notes: noNotes,
        withReplies: true,
        first: false,
      },
      {
        profile: profileWith({
          self: true,
          relation: null,
          moved: true,
          createdAt: null,
          followRequests: true,
          settingsUrl: "https://misskey.example/settings/profile",
        }),
        notes: noNotes,
        withReplies: false,
        first: true,
      },
    ],
    "user-list": [
      {
        profile: profileWith(),
        list: "followers",
        users: {
          items: [
            { user: bobOf("", "u4"), relation: null },
            {
              user: { ...bobOf("remote.example", "u5"), isBot: true },
              relation: { ...relation, following: true, followed: true },
            },
          ],
          next: "f1",
        },
        hidden: false,
        first: false,
      },
      {
        profile: profileWith({ followingCount: null }),
        list: "following",
        users: { items: [], next: null },
        hidden: true,
        first: true,
      },
      {
        profile: profileWith(),
        list: "following",
        users: { items: [], next: null },
        hidden: false,
        first: true,
      },
    ],
    "follow-requests": [
      { requests: { items: [], next: null }, first: true },
      {
        requests: { items: [{ user: bobOf() }], next: "r1" },
        first: false,
      },
    ],
    notifications: [
      {
        notifications: {
          items: [],
          next: null,
          newest: null,
          unread: 0,
          followRequests: false,
        },
        first: true,
      },
      {
        notifications: {
          items: Object.values(everyType),
          next: "m1",
          newest: "m-note",
          unread: 3,
          followRequests: false,
        },
        first: true,
      },
      {
        // Nobody knows who it was.
        notifications: {
          items: Object.values(everyType).map((item) => ({ ...item, by: [] })),
          next: null,
          newest: "m-note",
          unread: null,
          followRequests: null,
        },
        first: false,
      },
      {
        notifications: {
          items: [],
          next: "m2",
          newest: null,
          unread: null,
          followRequests: null,
        },
        first: false,
      },
    ],
    compose: [
      { composer: { textLimit: 3000, fileLimit: 1000, target: null } },
      {
        composer: {
          textLimit: 0,
          fileLimit: 1000,
          target: {
            note: noteWith({ text: "Hello", channel: "Cooking" }),
            quote: false,
            visibilities: ["public"],
            localOnly: true,
            recipients: [],
            omitted: 0,
          },
        },
      },
      {
        composer: {
          textLimit: 0,
          fileLimit: 1000,
          target: {
            note: noteWith({ text: "Hello", visibility: "specified" }),
            quote: false,
            visibilities: ["specified"],
            localOnly: false,
            recipients: [noteWith({}).author],
            omitted: 2,
          },
        },
      },
    ],
    "account-unusable": [
      { account: bob, disabledBy: null },
      { account: { ...bob, state: "disabled" }, disabledBy: "owner" },
      { account: { ...bob, state: "disabled" }, disabledBy: "administrator" },
    ],
    "server-problem": [
      { code: "server_unavailable", message: "It is down.", retryAt: null },
      { code: "not_found_on_server", message: "It is gone.", retryAt: null },
      { code: "permission_missing", message: "It is not.", retryAt: null },
      {
        code: "rate_limited",
        message: "Not so often.",
        retryAt: "2026-12-28T08:00:00Z",
      },
    ],
    "not-found": [{}],
    "server-error": [{}],
  };

export const pages = Object.entries(examples).flatMap(([name, list]) =>
  list.map((data) => ({ name, data }) as Page),
);
