# 10. Development

- The host needs Docker, make and git. Go, Node, sqlc and the linters run in
  pinned images.
- The Go module is called `mikao`, without a hosting address, so the
  sources build from any clone, wherever it is hosted.
- `master` holds releases, `dev` the work in progress. Each item is
  built on its own branch and merged into `dev`.

## Development stack

`compose.yaml` runs mikao, the renderer, PostgreSQL and Redis. Ports are
published on 127.0.0.1 only and containers have memory limits, since the
stack may share a host with others. It makes its key file by itself, on
the volume `keys`.

## Local Misskey

Two Misskey instances run locally, because connecting to several servers
is central to mikao: the current release and the
[oldest one supported](decisions/2026-12-29-optional-revocation.md). They do
not federate with each other, so remote users and notes are not covered
until that is added.

    make misskey-up      start both; make missing accounts and notes
    make test-misskey    run the tests that need them
    make test-misskey-web  approve mikao on their pages, read and
                         write notes, in a browser
    make misskey-down    stop them, keep their data
    make misskey-reset   remove them with their data

They are a compose project of their own, `mikao-misskey` in
`deploy/misskey/`: one pair serves all work trees of a host.

- They answer at `http://misskey-current.localhost:4101` and
  `http://misskey-oldest.localhost:4102`, in a browser on the host as
  well as in containers on the network `mikao-misskey`. `docker network
  connect mikao-misskey <container>` adds a running mikao to it.
- They serve files over plain HTTP. The content security policy allows
  that only for the hosts in `MIKAO_DEV_MISSKEY_HOSTS`.
- Each has an administrator, `admin`, and the users `alice` and `bob`
  with sample notes and access tokens. Names, passwords and tokens are
  in `~/.local/state/mikao/misskey-credentials.json`, which only its
  owner can read. `MIKAO_MISSKEY_CREDENTIALS` sets another path; it must
  be the same in all work trees.
- Tests have the build tag `misskey` and names beginning with
  `TestMisskey`. `internal/misskeytest` gives them the instances and
  makes accounts and tokens. A test that changes anything uses an
  account of its own, since limits and content belong to an account and
  other tests run at the same time.

### Forks

    make forks-up        start the forks; make missing accounts and notes
    make test-forks      run the tests above against them
    make test-forks-web  the same in a browser
    make forks-down      stop them, keep their data
    make forks-reset     remove them with their data

They are the compose project `mikao-forks` with a file of credentials of
its own. All together take about 2 GB of memory, and `make test-forks`
about a minute and a half.

| Name        | What it is                       | Address                           |
|-------------|----------------------------------|-----------------------------------|
| `sharkey`   | Sharkey                          | `http://sharkey.localhost:4103`   |
| `misskeyio` | the variant that misskey.io runs | `http://misskeyio.localhost:4104` |
| `yojoart`   | yojo-art, a fork of CherryPick   | `http://yojoart.localhost:4105`   |

`FORKS` names those that a target is for, all by default:

    make forks-up test-forks FORKS=misskeyio

- Sharkey limits every endpoint. The accounts of most tests have a role
  without limits. `TestMisskeyShortLimits` and the test in the browser use
  accounts with them.
- Some servers take a note or a file that is sent again within a minute
  for a repetition, so tests give each a text or content of its own.
- The pages of yojo-art load a script, styles and pictures from other hosts.
  The test in the browser reaches none, and gives the page a script that does
  nothing.
- Tests ask an instance what it can do, with the methods of
  `misskeytest.Instance`, and never look at its name or version.
- A new fork gets a service with a database of its own in
  `deploy/misskey/forks.yaml`, and a port, a URL and its name in `FORKS` in
  `forks.mk`.

## Local Mastodon

Two Mastodon instances run locally for [support of Mastodon
](05-misskey-access.md#mastodon-servers): the current release and the
[oldest one supported](decisions/2026-12-29-oldest-mastodon.md). They do not
federate and send no mail.

    make mastodon-up      start both; make missing accounts and posts
    make test-mastodon    run the tests that need them
    make test-mastodon-web  connect accounts on their pages, read,
                          follow and write with them, in a browser
    make mastodon-down    stop them, keep their data
    make mastodon-reset   remove them with their data

They are a compose project of their own, `mikao-mastodon` in
`deploy/mastodon/`: one pair serves all work trees of a host.

- They take about 1.4 GB of memory, 1.8 GB after the tests have run, and at
  most 4.5 GB. The images have 1.3 GB each and 0.5 GB for the streams, the
  data 100 MB. The first start
  takes a minute once the images are there, a later one half a minute, and
  the tests about one. `make ci` does not need them.
- They answer at `https://mastodon-current.localhost:4121` and
  `https://mastodon-oldest.localhost:4122`, on the host as well as in
  containers on the network `mikao-mastodon`.
- Mastodon insists on HTTPS. A proxy in front has an authority of its own,
  whose certificate Go takes from the file that `SSL_CERT_FILE` names. Their
  addresses are not public, so `internal/netguard` must exempt them.
- The streams of the current one are at `https://streaming-current.localhost:4121`,
  as big servers have them on a host of their own. Those of the other one are at
  the address of its web pages. `Hosts` of an instance names both hosts.
- The accounts of the current one have the domain `accounts.localhost`, which
  is not that of its web pages. Many servers are set up like that.
- Each has the users `alice` and `bob` with sample posts and access tokens, and
  alice two filters that match some of them. Tests change `carol` and `dave`, who
  have tokens too. `erin` has moved to bob, and `rita` is on a server that does not
  exist: she can be followed, but never confirms it. `make mastodon-up` makes
  accounts that are missing, and registers a new application and makes new tokens
  if the tests come to need more scopes.
  The password of all, the tokens and the certificate are in
  `~/.local/state/mikao/mastodon/`, which only its owner can read.
  `MIKAO_MASTODON_STATE` sets another directory; it must be the same in all
  work trees.
- Tests have the build tag `mastodon` and names beginning with
  `TestMastodon`. `internal/mastodontest` gives them the instances, and
  approves applications on their pages as a person does. The packages run one
  after the other, as they act with the same accounts.
- Mastodon allows five registrations of applications in ten minutes for an
  address. Both have the instances forget them first, so
  all tests of one run together can register that many.

## Tests

- Unit tests need no services. The Misskey client's use recorded or
  hand-written answers.
- Integration tests use a real PostgreSQL and Redis, one database per
  test. `make test` starts both for the run, with their data in memory,
  and removes them when it ends. They share the test container's network
  namespace, which has only a loopback interface, so runs cannot disturb
  each other and tests cannot reach the internet. `internal/dbtest`
  migrates one database per run and copies it for each test.
- Misskey tests run against the local instances and confirm what the
  design assumes about its API. They have a PostgreSQL and Redis of their
  own, like the integration tests.
- `misskeytest.Fake` answers like Misskey for connecting accounts,
  reading and writing notes, and users and following them. It can fail,
  also after it has done what it was asked to, lie, or let something else
  happen while it is asked. For browser tests it runs as a command, with
  a page to
  approve MiAuth sessions. It opens streams only after `SetStreaming`, so
  that other tests show how mikao works without them.
- `mastodontest.Fake` answers like Mastodon for connecting accounts, reading
  and writing with them, notifications and following, and sends whatever a test
  puts into a post. It opens streams only after `SetStreaming`, too, and tells
  through them only what a test has it tell. It refuses what the scopes of a
  token do not allow.
- Browser tests cover rendering with and without the renderer, and two
  accounts in two tabs. They fail on anything the browser complains
  about, such as blocked content or differing renderings. Each worker has
  its own mikao, database and Redis database.
- `make test-production` installs the production stack and uses it
  ([section 11](11-deployment.md)).

`make ci` includes the browser tests; `make web-e2e` runs them alone. Go
is tested and linted without the browser's files, which only `make
build` and the image embed.
