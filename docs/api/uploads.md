# Uploads

A file goes into the drive of the account first. The note then names it
by its id, in `fileIds`. mikao passes it on and keeps no copy. A file
that no note uses stays in the drive, and can only be deleted on the
server. A Mastodon server has no drive: it deletes such a file after a
day, as [`keptUntil`](reading.md#notefile) says. mikao waits there for up
to a minute until the server has processed a video or a sound.

### `POST /api/v1/accounts/{account}/files`

Uploads a file. The body is the file itself, not JSON and not a form.

| Header                | Meaning                                       |
|-----------------------|-----------------------------------------------|
| `Content-Type`        | has to be `application/octet-stream`. The server finds out the type of the file by itself |
| `Content-Length`      | has to be there. `Transfer-Encoding: chunked` is refused |
| `Content-Disposition` | has the name, such as `attachment; filename*=UTF-8''red%20tulips.png`. It may be missing |

Answers `201` with a [NoteFile](reading.md#notefile).

- The file may be as large as the server allows, and 1 GiB at most.
- The upload may take 30 minutes. It ends if nothing arrives for 30
  seconds.
- A user can upload three files at the same time. A further one waits
  for up to 30 seconds, and is then refused with `busy`.
- If a file is refused, mikao reads up to 16 MiB of the rest, for up to
  10 seconds, before it answers, since many clients look at the answer
  only after they have sent everything.

**Repeating it can make a second file.** There is no key as for notes.
The file is not shown to anybody before a note has it, so that does no
harm but take space.

Errors: `media_type`, `length_required`, `upload_broken`,
`file_too_large`, `file_refused`, `drive_full`, and `invalid` with the
field `file` if it is empty or larger than the known limit. After
`outcome_unknown` the file may be in the drive.

```http
POST /api/v1/accounts/alice@misskey.example/files
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed
Content-Type: application/octet-stream
Content-Disposition: attachment; filename*=UTF-8''tulips.png
Content-Length: 19

<the bytes of the file>
```

```http
201 Created

{
  "id": "f00001", "name": "tulips.png", "type": "image/png", "size": 19,
  "url": "https://misskey.example/media/avatar.svg",
  "thumbnailUrl": "https://misskey.example/media/avatar.svg",
  "description": "", "sensitive": false, "width": 0, "height": 0
}
```

### `PUT /api/v1/accounts/{account}/files/{id}`

Sets the description of a file and whether it is sensitive. Do so before
the note is posted.

| Field         | Type    | Meaning                                        |
|---------------|---------|------------------------------------------------|
| `description` | string  | at most `descriptionLimit` characters, or empty for none |
| `sensitive`   | boolean | refused as `invalid` with `sensitiveNotes` in [`can`](pages.md#abilities), where the [post](writing.md#post) says it |

Answers `200` with a [NoteFile](reading.md#notefile). Both fields are
set each time, so a missing one empties what was there.

```http
PUT /api/v1/accounts/alice@misskey.example/files/f00001
Mikao-Connection: 01a2bfa9-ad18-7c19-a46f-a513978cf6ed

{"description": "Red tulips in a row", "sensitive": false}
```

```http
200 OK

{
  "id": "f00001", "name": "tulips.png", "type": "image/png", "size": 19,
  "url": "https://misskey.example/media/avatar.svg",
  "thumbnailUrl": "https://misskey.example/media/avatar.svg",
  "description": "Red tulips in a row", "sensitive": false, "width": 0,
  "height": 0
}
```
