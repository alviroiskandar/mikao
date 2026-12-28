import type { ComponentType } from "react";

import type { Page } from "./pagedata.gen";
import { AccountSettings } from "./pages/AccountSettings";
import { AdminAudit } from "./pages/AdminAudit";
import { AdminNewUser } from "./pages/AdminNewUser";
import { AdminUser } from "./pages/AdminUser";
import { AdminUsers } from "./pages/AdminUsers";
import { Front } from "./pages/Front";
import { Login } from "./pages/Login";
import { NotFound } from "./pages/NotFound";
import { ServerError } from "./pages/ServerError";
import { Start } from "./pages/Start";
import { SystemSettings } from "./pages/SystemSettings";

export interface Head {
  title: string;
  /** Only pages open to search engines need one. */
  description?: string;
}

interface Definition<D> {
  Component: ComponentType<{ data: D }>;
  head(data: D): Head;
}

type DataOf<N extends Page["name"]> = Extract<Page, { name: N }>["data"];

/** How to show each page that Go can send; docs/design/06-web.md. */
const definitions: { [N in Page["name"]]: Definition<DataOf<N>> } = {
  front: {
    Component: Front,
    head: () => ({
      title: "mikao - a web client for several Misskey accounts",
      description:
        "mikao is a self-hosted web client for Misskey. Connect several accounts, on one server or many, and use them side by side.",
    }),
  },
  start: {
    Component: Start,
    head: () => ({ title: "Your accounts - mikao" }),
  },
  login: {
    Component: Login,
    head: () => ({ title: "Log in - mikao" }),
  },
  "account-settings": {
    Component: AccountSettings,
    head: () => ({ title: "Settings - mikao" }),
  },
  "system-settings": {
    Component: SystemSettings,
    head: () => ({ title: "System settings - mikao" }),
  },
  "admin-users": {
    Component: AdminUsers,
    head: () => ({ title: "Users - mikao" }),
  },
  "admin-new-user": {
    Component: AdminNewUser,
    head: () => ({ title: "New user - mikao" }),
  },
  "admin-user": {
    Component: AdminUser,
    head: ({ user }) => ({ title: `${user.name} - mikao` }),
  },
  "admin-audit": {
    Component: AdminAudit,
    head: () => ({ title: "Audit log - mikao" }),
  },
  "not-found": {
    Component: NotFound,
    head: () => ({ title: "Page not found - mikao" }),
  },
  "server-error": {
    Component: ServerError,
    head: () => ({ title: "Something went wrong - mikao" }),
  },
};

function definitionOf<N extends Page["name"]>(name: N): Definition<DataOf<N>> {
  return definitions[name];
}

export function isKnown(page: Page): boolean {
  return Object.hasOwn(definitions, page.name);
}

export function headOf(page: Page): Head {
  return definitionOf(page.name).head(page.data);
}

export function PageContent({ page }: { page: Page }) {
  const { Component } = definitionOf(page.name);
  return <Component data={page.data} />;
}
