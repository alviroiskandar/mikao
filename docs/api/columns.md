# Columns

How the user has arranged the columns of advanced mode. What the columns
show comes from the [pages](pages.md) of the accounts.

### `GET /api/v1/me/columns`

Answers `200` with a [ColumnLayout](#columnlayout). It is empty and has the
version 0 if the user has arranged none.

```http
GET /api/v1/me/columns
```

```http
200 OK

{
  "version": 3,
  "places": [
    {
      "width": 340,
      "columns": [
        {
          "id": "c1", "connection": "01a2bfa9-ad18-7c19-a46f-a513978cf6ed",
          "kind": "home", "user": "", "share": 1
        }
      ]
    }
  ],
  "quiet": []
}
```

### `PUT /api/v1/me/columns`

Replaces them. The body is a [ColumnLayout](#columnlayout):

| Field     | Type                                | Meaning                 |
|-----------|-------------------------------------|-------------------------|
| `version` | number                              | the one that the client has read |
| `places`  | list of [ColumnPlace](#columnplace) | as they shall be        |
| `quiet`   | list of string                      | likewise                |

Answers `200` with the [ColumnLayout](#columnlayout) that is stored now. It
has the next version, and lacks what belonged to connections that are not the
user's, or not any more.

Errors: `columns_changed` if there is another version since. Read it, make
the same change to it and send that. `invalid` for what breaks a rule below.

```http
PUT /api/v1/me/columns

{"version": 3, "places": [], "quiet": []}
```

```http
200 OK

{"version": 4, "places": [], "quiet": []}
```

### ColumnLayout

| Field     | Type                                | Meaning                 |
|-----------|-------------------------------------|-------------------------|
| `version` | number                              | counts the changes      |
| `places`  | list of [ColumnPlace](#columnplace) | from left to right. They have 20 columns at most |
| `quiet`   | list of string                      | the ids of connections whose columns do not get new notes by themselves |

### ColumnPlace

| Field     | Type                      | Meaning                           |
|-----------|---------------------------|-----------------------------------|
| `width`   | number                    | in pixels, from 280 to 800 in steps of 20 |
| `columns` | list of [Column](#column) | one, or several one below the other |

### Column

| Field        | Type   | Meaning                                           |
|--------------|--------|---------------------------------------------------|
| `id`         | string | up to 16 lowercase letters and digits, which no other column has. The client makes it up |
| `connection` | string | the `id` of the [connection](connections.md#connection) |
| `kind`       | string | what it shows. One of `home`, `local`, `social`, `global`, `notifications`, `scheduled` and `user` |
| `user`       | string | for the kind `user` whose profile, as in the URL of its page; empty for others |
| `share`      | number | from 1 to 12: how much of the height it takes, in relation to the others in its place |
