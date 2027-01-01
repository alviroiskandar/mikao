import type { ComponentType } from "react";

import { ColumnsPage } from "./advanced/ColumnsPage";
import { acct } from "./notes/account";
import type { Page, View } from "./pagedata.gen";
import { AccountSettings } from "./pages/AccountSettings";
import { AccountUnusable } from "./pages/AccountUnusable";
import { AdminAudit } from "./pages/AdminAudit";
import { AdminConnections } from "./pages/AdminConnections";
import { AdminNewUser } from "./pages/AdminNewUser";
import { AdminUser } from "./pages/AdminUser";
import { AdminUsers } from "./pages/AdminUsers";
import { Compose, titleOfComposer } from "./pages/Compose";
import { ConnectionSettings } from "./pages/ConnectionSettings";
import { EditScheduled } from "./pages/EditScheduled";
import { FollowRequests } from "./pages/FollowRequests";
import { Front } from "./pages/Front";
import { Hashtag } from "./pages/Hashtag";
import { Login } from "./pages/Login";
import { MiAuthReturn } from "./pages/MiAuthReturn";
import { NoteReactions } from "./pages/NoteReactions";
import { NoteThread } from "./pages/NoteThread";
import { NotFound } from "./pages/NotFound";
import { Notifications } from "./pages/Notifications";
import { Scheduled } from "./pages/Scheduled";
import { ServerError } from "./pages/ServerError";
import { ServerProblem, titleOf } from "./pages/ServerProblem";
import { Start } from "./pages/Start";
import { SystemSettings } from "./pages/SystemSettings";
import { Timeline } from "./pages/Timeline";
import { listLabels, UserList } from "./pages/UserList";
import { UserProfile } from "./pages/UserProfile";
import { wordsOf } from "./words";

export interface Head {
  title: string;
  /** Only pages open to search engines need one. */
  description?: string;
}

interface Definition<D> {
  Component: ComponentType<{ data: D }>;
  head(data: D, words: ReturnType<typeof wordsOf>): Head;
}

type DataOf<N extends Page["name"]> = Extract<Page, { name: N }>["data"];

/** How to show each page that Go can send; docs/design/06-web.md. */
const definitions: { [N in Page["name"]]: Definition<DataOf<N>> } = {
  front: {
    Component: Front,
    head: () => ({
      title: "mikao - a web client for several Misskey and Mastodon accounts",
      description:
        "mikao is a self-hosted web client for Misskey and Mastodon. Connect several accounts, on one server or many, and use them side by side.",
    }),
  },
  start: {
    Component: Start,
    head: () => ({ title: "Your accounts - mikao" }),
  },
  columns: {
    Component: ColumnsPage,
    head: () => ({ title: "Columns - mikao" }),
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
  "connection-settings": {
    Component: ConnectionSettings,
    head: () => ({ title: "Connections - mikao" }),
  },
  "miauth-return": {
    Component: MiAuthReturn,
    head: () => ({ title: "Connect an account - mikao" }),
  },
  "admin-connections": {
    Component: AdminConnections,
    head: () => ({ title: "Connections of users - mikao" }),
  },
  timeline: {
    Component: Timeline,
    head: ({ name }, { timelines }) => ({
      title: `${timelines[name]} - mikao`,
    }),
  },
  hashtag: {
    Component: Hashtag,
    head: ({ hashtag }) => ({ title: `#${hashtag} - mikao` }),
  },
  note: {
    Component: NoteThread,
    head: ({ thread: { note } }, { Note }) => ({
      title: `${Note} by @${acct(note.author.username, note.author.host)} - mikao`,
    }),
  },
  "note-reactions": {
    Component: NoteReactions,
    head: ({ note }, { Reactions, note: word }) => ({
      title: `${Reactions} to a ${word} by @${acct(note.author.username, note.author.host)} - mikao`,
    }),
  },
  "user-profile": {
    Component: UserProfile,
    head: ({ profile }) => ({ title: `@${profile.acct} - mikao` }),
  },
  "user-list": {
    Component: UserList,
    head: ({ profile, list }) => ({
      title: `${listLabels[list]} of @${profile.acct} - mikao`,
    }),
  },
  "follow-requests": {
    Component: FollowRequests,
    head: () => ({ title: "Follow requests - mikao" }),
  },
  notifications: {
    Component: Notifications,
    head: () => ({ title: "Notifications - mikao" }),
  },
  compose: {
    Component: Compose,
    head: ({ composer }, words) => ({
      title: `${titleOfComposer(composer, words)} - mikao`,
    }),
  },
  scheduled: {
    Component: Scheduled,
    head: () => ({ title: "Scheduled posts - mikao" }),
  },
  "edit-scheduled": {
    Component: EditScheduled,
    head: () => ({ title: "Change a scheduled post - mikao" }),
  },
  "account-unusable": {
    Component: AccountUnusable,
    head: () => ({ title: "Not usable - mikao" }),
  },
  "server-problem": {
    Component: ServerProblem,
    head: (data) => ({ title: `${titleOf(data)} - mikao` }),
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

/** Tabs begin with the account, if the page belongs to one. */
export function headOf({ page, account }: View): Head {
  const head = definitionOf(page.name).head(page.data, wordsOf(account));
  if (account === null) return head;
  return { ...head, title: `${account.address}: ${head.title}` };
}

/** The title of a page without what all have in common. */
export const titleOfView = ({ page, account }: View) =>
  definitionOf(page.name)
    .head(page.data, wordsOf(account))
    .title.replace(/ - mikao$/, "");

export function PageContent({ page }: { page: Page }) {
  const { Component } = definitionOf(page.name);
  return <Component data={page.data} />;
}
