# 1. Overview

mikao is a web client for Misskey and Mastodon, started for personal use and built
for a small number of people on one installation. Its reason to exist is
using several accounts at once without mixing them up.

## First version

- Several accounts per mikao user, on any servers.
- Home, local, social and global timelines, and note threads, updated
  live.
- Notes: post, reply, renote, quote, delete, schedule; visibility,
  content warnings, attachments, polls and custom emoji.
- Reactions, with custom emoji.
- Notifications.
- Profiles, one's own and others': notes, followers, following; follow,
  unfollow, and answer follow requests.
- Administration of users, connected accounts and system settings.
- A command line tool covering the same functions.
- A code from an authenticator app as a second login step, for those who
  want one.

It works with Misskey from release 2026.9.0 on, with Sharkey from
2025.4.7 on, with yojo-art from 1.12.0 on, and with the variant that
misskey.io runs ([decision](decisions/2026-12-29-supported-forks.md)).

With accounts on Mastodon servers from 4.7.0 on
([decision](decisions/2026-12-29-oldest-mastodon.md)), it does the same, but for
updates while a page is open and for what Mastodon does not have.

## Later

- Chat, lists, antennas, clips, channels, search, drive management,
  mute and block.
- Automation: actions run by rules and conditions, and convenient
  control of bot accounts.
- Further forks of Misskey.
- [Live updates with accounts on Mastodon servers](../todo/mastodon.md).

The design leaves room for automation in one way only: every action on
an account goes through one service (section 2) that takes the
acting party as an argument. Nothing else is built for it in advance.

## Not planned

- Being a server or taking part in federation.
- Keeping an archive of what servers have (section 8).
