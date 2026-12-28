import type { Page } from "../src/pagedata.gen";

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
    "not-found": [{}],
    "server-error": [{}],
  };

export const pages = Object.entries(examples).flatMap(([name, list]) =>
  list.map((data) => ({ name, data }) as Page),
);
