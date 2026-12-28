# note-display

Render notes, MFM, custom emoji, media, polls and content warnings.

## Why

Timelines, threads, profiles and notifications all show notes.

## Scope

- Components with tests, on sample data.

## Design notes

- design.md section 6, untrusted content. Same result on the server and
  in the browser.

## Depends on

- `frontend-skeleton`

## Done when

- Tests cover hostile links and markup, deep nesting and hidden notes.
