import type {
  Account,
  Connection,
  ManagedConnection,
  Page,
} from "../src/pagedata.gen";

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
const [alice, bob] = accounts as [Account, Account];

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
        ],
      },
    ],
    "connection-settings": [
      { connections: [], next: null, open: true },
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
    "account-home": [{ account: alice }],
    "account-unusable": [
      { account: bob, disabledBy: null },
      { account: { ...bob, state: "disabled" }, disabledBy: "owner" },
      { account: { ...bob, state: "disabled" }, disabledBy: "administrator" },
    ],
    "not-found": [{}],
    "server-error": [{}],
  };

export const pages = Object.entries(examples).flatMap(([name, list]) =>
  list.map((data) => ({ name, data }) as Page),
);
