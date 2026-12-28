import type { Page, Reader, User } from "../src/pagedata.gen";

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

/** At least one example of every page; the tests render each of them. */
const examples: { [N in Page["name"]]: Extract<Page, { name: N }>["data"][] } =
  {
    front: [{}],
    start: [{}],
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
    "not-found": [{}],
    "server-error": [{}],
  };

export const pages = Object.entries(examples).flatMap(([name, list]) =>
  list.map((data) => ({ name, data }) as Page),
);
