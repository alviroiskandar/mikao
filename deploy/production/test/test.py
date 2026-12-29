#!/usr/bin/env python3
"""Install the production stack as docs/setup.md says, and use it.

Everything runs under a random project name, on ports that Docker picks on
127.0.0.1, with certificates from an authority of Caddy's own, and is
removed in the end. "make test-production" sets the environment:

FAKESERVER    the program internal/misskeytest/fakeserver
NGINX_IMAGE   for the variant with a reverse proxy on the host
WORK          an existing directory for temporary files
"""

import base64
import contextlib
import gzip
import hashlib
import hmac
import http.client
import json
import os
import pathlib
import re
import secrets
import shutil
import signal
import socket
import ssl
import struct
import subprocess
import sys
import tempfile
import time
import urllib.parse

PRODUCTION = pathlib.Path(__file__).resolve().parent.parent
TEST = PRODUCTION / "test"
HOST = "mikao.example"
ORIGIN = f"https://{HOST}"
RETURN_PAGE = "/settings/connections/miauth"
PROJECT = f"mikao-production-{secrets.token_hex(4)}"
STUB = f"{PROJECT}-stub"
NGINX = f"{PROJECT}-nginx"
MISSKEY = f"{PROJECT}-misskey"
ACCOUNT = "/api/v1/accounts/bob@misskey.example:3000"
PASSWORDS = {name: f"{name} {secrets.token_hex(12)}" for name in ("alice", "bob")}
# The authenticator apps of users with a second login step, by name.
APPS = {}
# Must appear in no log.
MARKER = f"secret{secrets.token_hex(12)}"

work = pathlib.Path(tempfile.mkdtemp(prefix="production-", dir=os.environ["WORK"]))
installation = work / "installation"
backups = work / "backups"
started = time.monotonic()

# Scripts and "docker compose" get these from here, everything else from
# the .env that init.sh writes.
environment = os.environ | {
    "COMPOSE_PROJECT_NAME": PROJECT,
    "MIKAO_IMAGE": PROJECT,
    "MIKAO_HTTP_PORT": "127.0.0.1:0",
    "MIKAO_HTTPS_PORT": "127.0.0.1:0",
    "MIKAO_PORT": "0",
}


def step(text):
    print(f"{time.monotonic() - started:5.0f}s  {text}", flush=True)


def check(condition, *details):
    if not condition:
        raise AssertionError(" ".join(str(detail) for detail in details))


def run(*command, stdin=None, fails=False, timeout=300, cwd=None, merge=True):
    """Runs a command and returns what it prints. With fails it must fail."""
    done = subprocess.run(
        [str(part) for part in command],
        input=stdin,
        stdin=subprocess.DEVNULL if stdin is None else None,
        stdout=subprocess.PIPE,
        stderr=subprocess.STDOUT if merge else None,
        timeout=timeout,
        cwd=cwd or work,
        env=environment,
        text=True,
        check=False,
    )
    if (done.returncode != 0) != fails:
        raise AssertionError(f"{command} ended with {done.returncode}:\n{done.stdout}")
    return done.stdout


def compose(*arguments, **options):
    return run("docker", "compose", *arguments, cwd=installation, **options)


def script(name, *arguments, **options):
    return run(PRODUCTION / name, *arguments, **options)


def mikao(*arguments, **options):
    return compose("exec", "-T", "mikao", "mikao", *arguments, merge=False, **options)


def sql(statement, database="mikao"):
    return compose("exec", "-T", "postgres", "psql", "--username=postgres",
                   f"--dbname={database}", "-qAt", f"--command={statement}").strip()


def container(service):
    return compose("ps", "--all", "--quiet", service).strip()


def inspect(name, kind="container"):
    return json.loads(run("docker", kind, "inspect", name))[0]


def port(service, inner):
    return int(compose("port", service, inner).strip().rsplit(":", 1)[1])


def wait_until(condition, what, limit=60):
    end = time.monotonic() + limit
    while not condition():
        check(time.monotonic() < end, "waited too long until", what)
        time.sleep(0.2)


def use_files(*names):
    """Adds files at the end of COMPOSE_FILE, as docs/setup.md describes."""
    path = installation / ".env"
    text, count = re.subn(
        r"^(COMPOSE_FILE=.*)$",
        lambda found: ":".join([found[1], *(str(TEST / name) for name in names)]),
        path.read_text(), flags=re.M)
    check(count == 1, "no COMPOSE_FILE in .env")
    path.write_text(text)


class Client:
    """A browser as far as mikao can tell, which believes one authority."""

    def __init__(self, authority, https):
        self.context = ssl.create_default_context(cadata=authority)
        self.https = https
        self.cookies = {}

    def socket(self):
        raw = socket.create_connection(("127.0.0.1", self.https), timeout=20)
        return self.context.wrap_socket(raw, server_hostname=HOST)

    def request(self, method, path, body=None, headers=None):
        sent = {"Origin": ORIGIN, "Sec-Fetch-Site": "same-origin"} | (headers or {})
        if method != "GET" and path.startswith(ACCOUNT):
            shown = json.loads(mikao("account", "show", "bob@misskey.example:3000", "--json"))
            sent["Mikao-Connection"] = shown["id"]
        connection = http.client.HTTPSConnection(HOST, timeout=20)
        connection.sock = self.socket()
        if self.cookies:
            sent["Cookie"] = "; ".join(f"{k}={v}" for k, v in self.cookies.items())
        if body is not None:
            if not isinstance(body, bytes):
                body = json.dumps(body)
                sent["Content-Type"] = "application/json"
        with contextlib.closing(connection):
            connection.request(method, path, body, sent)
            answer = connection.getresponse()
            answer.data = answer.read()
        for cookie in answer.headers.get_all("Set-Cookie") or []:
            name, value = cookie.split(";")[0].split("=", 1)
            self.cookies[name] = value
        return answer

    def try_login(self, name, headers=None, **more):
        self.cookies = {}
        return self.request("POST", "/api/v1/login",
                            {"name": name, "password": PASSWORDS[name]} | more, headers)

    def log_in(self, name, headers=None):
        code = {"code": APPS[name].code()} if name in APPS else {}
        answer = self.try_login(name, headers, **code)
        check(answer.status == 204, "login:", answer.status, answer.data)


class App:
    """An authenticator app. mikao takes each of its codes once."""

    def __init__(self, secret):
        self.secret = secret
        self.last = 0
        self.recovery = []

    def code(self):
        now = int(time.time()) // 30
        self.last = max(self.last + 1, now)
        # The next one is good already, which is nearly always enough. The
        # one before might not be any more when it arrives.
        wait_until(lambda: self.last <= int(time.time()) // 30 + 1, "there is another code", 40)
        digest = hmac.digest(base64.b32decode(self.secret), struct.pack(">Q", self.last), hashlib.sha1)
        number = struct.unpack_from(">I", digest, digest[-1] & 15)[0] & 0x7FFFFFFF
        return f"{number % 1_000_000:06}"


def start_fake():
    """Starts the fake Misskey. It knows access tokens only while it runs, so
    it is not part of the stack, which is taken down more than once."""
    run("docker", "run", "--detach", "--name", MISSKEY, "--memory", "64m", "--cpus", "1",
        "--network", f"{PROJECT}_outside", "--network-alias", "misskey.example",
        "--publish", "127.0.0.1:0:3000",
        "--volume", f"{os.environ['FAKESERVER']}:/fakeserver:ro", "--entrypoint", "/fakeserver",
        PROJECT, "-listen", ":3000", "-name", "misskey.example")


def fake(path, **form):
    """Sends a form to the fake Misskey, and returns the answer."""
    bound = run("docker", "port", MISSKEY, "3000/tcp").strip()
    connection = http.client.HTTPConnection(bound, timeout=20)
    with contextlib.closing(connection):
        connection.request("POST", path, urllib.parse.urlencode(form),
                           {"Content-Type": "application/x-www-form-urlencoded"})
        answer = connection.getresponse()
        answer.data = answer.read().decode()
    return answer


def last_login():
    entries = json.loads(mikao("audit", "list", "--json", "--limit", "20"))["items"]
    return next(e for e in entries if e["action"] == "user.login")["details"]["address"]


def install():
    step("init.sh")
    script("init.sh", installation, HOST, timeout=900)
    env = (installation / ".env").read_text()
    kept = {name: (installation / name).read_bytes() for name in
            (".env", "secrets/database-password", "secrets/key/mikao.key")}
    script("init.sh", "--own-proxy", installation, "other.example", timeout=900)
    for name, content in kept.items():
        check((installation / name).read_bytes() == content, "init.sh replaced", name)
    for name, mode in (("", 0o700), (".env", 0o600), ("secrets", 0o700),
                       ("secrets/key", 0o700), ("secrets/key/mikao.key", 0o600)):
        found = (installation / name).stat().st_mode & 0o777
        check(found == mode, name, "has the mode", oct(found))
    password = kept["secrets/database-password"].decode()
    check(len(password) >= 32 and password not in env, "bad database password")

    # As it is without the test's own options.
    compose("run", "--rm", "--no-deps", "-T", "caddy",
            "caddy", "validate", "--config", "/etc/caddy/Caddyfile")
    use_files("compose.yaml", "caddy.yaml")
    step("first start")
    compose("up", "--detach", "--wait", "--wait-timeout", "120")
    for name, command in (("alice", ("bootstrap", "alice")),
                          ("bob", ("user", "create", "bob"))):
        mikao(*command, stdin=PASSWORDS[name] + "\n")
    start_fake()


def new_client():
    compose("cp", "caddy:/data/caddy/pki/authorities/local/root.crt", work / "root.crt")
    (work / "root.crt").chmod(0o644)  # Containers read it too.
    return Client((work / "root.crt").read_text(), port("caddy", "443"))


def check_containers():
    step("containers and networks")
    networks = {}
    for service in ("caddy", "mikao", "migrate", "renderer", "postgres", "redis"):
        found = inspect(container(service))
        host, config = found["HostConfig"], found["Config"]
        check(host["ReadonlyRootfs"], service, "can write")
        check(host["CapDrop"] == ["ALL"] and not host["CapAdd"], service, "has capabilities")
        check("no-new-privileges:true" in host["SecurityOpt"], service, "can gain privileges")
        check(host["Memory"] > 0 and host["PidsLimit"], service, "has no limits")
        check(config["User"].split(":")[0] not in ("", "0", "root")
              or service == "renderer" and config["User"] == "node", service, "is root")
        published = {p for p, bound in (host["PortBindings"] or {}).items() if bound}
        check(bool(published) == (service == "caddy"), service, "publishes", published)
        secret = (installation / "secrets/database-password").read_text()
        check(secret not in json.dumps(found), service, "shows the database password")
        for name in found["NetworkSettings"]["Networks"]:
            networks.setdefault(name.removeprefix(f"{PROJECT}_"), set()).add(service)
    check(networks == {
        "entrance": {"caddy"},
        "proxy": {"caddy", "mikao"},
        "outside": {"mikao"},
        "database": {"mikao", "migrate", "postgres"},
        "cache": {"mikao", "redis"},
        "renderer": {"mikao", "renderer"},
    }, networks)
    for name in networks:
        internal = inspect(f"{PROJECT}_{name}", "network")["Internal"]
        check(internal == (name not in ("entrance", "outside")), name, "internal:", internal)
    # mikao's user is not a superuser, and the superuser has no password.
    check(sql("SELECT rolname, rolsuper, rolpassword IS NULL FROM pg_authid "
              "WHERE rolname IN ('mikao', 'postgres') ORDER BY 1")
          == "mikao|f|f\npostgres|t|t", "wrong roles")


def check_https(client):
    step("HTTPS through the proxy")
    plain = http.client.HTTPConnection("127.0.0.1", port("caddy", "80"), timeout=20)
    with contextlib.closing(plain):
        plain.request("GET", "/login", headers={"Host": HOST})
        answer = plain.getresponse()
        check(answer.status == 308 and answer.getheader("Location") == f"{ORIGIN}/login",
              "no redirect to HTTPS:", answer.status, answer.getheader("Location"))

    answer = client.request("GET", "/", headers={"Accept-Encoding": "gzip"})
    check(answer.status == 200, "front page:", answer.status)
    check(answer.getheader("Content-Encoding") == "gzip", "the page is not compressed")
    page = gzip.decompress(answer.data).decode()
    check("<h1>" in page, "the page is not rendered on the server")
    check(f'<link rel="canonical" href="{ORIGIN}/"' in page, "wrong origin")
    check(answer.getheader("Strict-Transport-Security") == "max-age=31536000", "no HSTS")
    check("default-src 'none'" in answer.getheader("Content-Security-Policy", ""), "no CSP")
    script_url = re.search(r'src="(/assets/[^"]+\.js)"', page)[1]
    for encoding in ("gzip", "zstd"):
        answer = client.request("GET", script_url, headers={"Accept-Encoding": encoding})
        check(answer.getheader("Content-Encoding") == encoding, "the script is not", encoding)
    check("immutable" in answer.getheader("Cache-Control", ""), "the script is not cached")

    foreign = client.request("POST", "/api/v1/login", {"name": "x", "password": "x"},
                             {"Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site"})
    check(foreign.status == 403, "request from another site:", foreign.status)


def check_addresses():
    """Another container logs in and claims to be somebody else."""
    step("client addresses")
    entrance = inspect(f"{PROJECT}_entrance", "network")
    subnets = [c["Subnet"] for c in entrance["IPAM"]["Config"]]
    check(any(":" in s for s in subnets) and any("." in s for s in subnets), subnets)
    caddy = inspect(container("caddy"))["NetworkSettings"]["Networks"][f"{PROJECT}_entrance"]
    program = """
        const { networkInterfaces } = require("node:os");
        fetch("https://mikao.example/api/v1/login", {
          method: "POST",
          headers: {
            "Content-Type": "application/json",
            "X-Forwarded-For": "203.0.113.9",
            "Forwarded": "for=203.0.113.9",
          },
          body: process.env.LOGIN,
        }).then((answer) => console.log(JSON.stringify({
          status: answer.status,
          own: Object.values(networkInterfaces()).flat().map((i) => i.address),
        })));"""
    for address in (caddy["IPAddress"], caddy["GlobalIPv6Address"]):
        printed = run(
            "docker", "run", "--rm", "--memory", "256m", "--cpus", "1",
            "--network", f"{PROJECT}_entrance", "--add-host", f"{HOST}:{address}",
            "--volume", f"{work}/root.crt:/root.crt:ro",
            "--env", "NODE_EXTRA_CA_CERTS=/root.crt",
            "--env", "LOGIN=" + json.dumps({"name": "bob", "password": PASSWORDS["bob"]}),
            f"{PROJECT}-renderer", "node", "-e", program, merge=False)
        result = json.loads(printed)
        check(result["status"] == 204, "login from a container:", result)
        found = last_login()
        check(found in result["own"] and (":" in found) == (":" in address),
              "mikao saw", found, "and not one of", result["own"])


def connect_account(client):
    step("connecting an account with MiAuth")
    client.log_in("bob")
    answer = client.request("POST", "/api/v1/me/miauth", {"server": "http://misskey.example:3000"})
    check(answer.status == 200, "begin:", answer.status, answer.data)
    url = urllib.parse.urlsplit(json.loads(answer.data)["url"])
    callback = urllib.parse.parse_qs(url.query)["callback"][0]
    check(callback == ORIGIN + RETURN_PAGE, "callback:", callback)
    approved = fake(f"{url.path}?{url.query}", username="bob")
    back = approved.getheader("Location")
    session = back.partition("session=")[2]
    check(approved.status == 303 and session, "approval:", approved.status, back)
    answer = client.request("GET", back.removeprefix(ORIGIN),
                            headers={"Referer": f"https://misskey.example/?session={session}"})
    check(answer.status == 200, "return page:", answer.status)
    check(answer.getheader("Referrer-Policy") == "no-referrer", "wrong Referrer-Policy")
    answer = client.request("POST", "/api/v1/me/miauth/complete", {"session": session})
    check(answer.status == 200, "complete:", answer.status, answer.data)
    check_connection()
    answer = upload(client)
    check(answer.status == 201, "upload:", answer.status, answer.data)
    fake("/test/streaming", on="true")
    check_stream(client, b'"type":"live"')
    return session


def check_connection():
    shown = json.loads(mikao("account", "check", "bob@misskey.example:3000", "--json"))
    check(shown["state"] == "active", "the connection is", shown["state"])


def upload(client):
    """Attaches a file that is larger than many proxies allow."""
    return client.request("POST", ACCOUNT + "/files", bytes(3 << 20),
                          {"Content-Type": "application/octet-stream",
                           "Content-Disposition": "attachment; filename=zeros"})


def check_cli():
    """The service for commands that need more than the server's container."""
    step("a command in a container of its own")
    picture = work / "picture.png"
    picture.write_bytes(b"a picture")
    printed = compose("run", "--rm", "--no-deps", "-T", "--volume", f"{picture}:/files/picture.png:ro",
                      "cli", "note", "post", "with a file", "--file", "/files/picture.png",
                      "--account", "bob@misskey.example:3000", "--json", merge=False)
    check(len(json.loads(printed)["note"]["files"]) == 1, "the note has no file:", printed)


def check_stream(client, expected):
    """An open page gets live updates, or is told why it does not."""
    shown = json.loads(mikao("account", "show", "bob@misskey.example:3000", "--json"))
    cookies = "; ".join(f"{k}={v}" for k, v in client.cookies.items())
    with client.socket() as connection:
        connection.sendall(
            f"GET /api/v1/accounts/bob@misskey.example:3000/stream?connection={shown['id']} HTTP/1.1\r\n"
            f"Host: {HOST}\r\nOrigin: {ORIGIN}\r\nCookie: {cookies}\r\n"
            "Upgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\n"
            "Sec-WebSocket-Key: AAAAAAAAAAAAAAAAAAAAAA==\r\n\r\n".encode())
        answer = b""
        while expected not in answer.partition(b"\r\n\r\n")[2]:
            part = connection.recv(4096)
            check(part, "the stream ended after", answer)
            answer += part
    check(b" 101 " in answer.split(b"\r\n")[0], "no WebSocket:", answer)


def protect(name):
    """Turns the second login step of a user on."""
    client = new_client()
    client.log_in(name)
    proof = {"current": PASSWORDS[name]}
    answer = client.request("POST", "/api/v1/me/totp/secret", proof)
    check(answer.status == 200, "begin the second step:", answer.status, answer.data)
    made = json.loads(answer.data)
    check(f"/{HOST}:{name}?" in made["uri"], "the app would show", made["uri"])
    app = App(made["secret"])
    answer = client.request("PUT", "/api/v1/me/totp", proof | {"secret": app.secret, "code": app.code()})
    check(answer.status == 200, "turn it on:", answer.status, answer.data)
    app.recovery = json.loads(answer.data)["recoveryCodes"]
    APPS[name] = app


def check_code(expected, name="alice", **code):
    """Tries to log in with a code, or without one."""
    answer = new_client().try_login(name, **code)
    found = answer.status if answer.status < 300 else json.loads(answer.data)["error"]["code"]
    check(found == expected, "login with", *code, "gave", found, "and not", expected)


POSTS = ACCOUNT + "/scheduled"


def plan(text, seconds):
    """What the API takes for a post that is due this many seconds from now."""
    at = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime(time.time() + seconds))
    return {"at": at, "post": {"text": text, "visibility": "home"}, "files": [], "recipients": []}


def schedule(client, text, seconds):
    answer = client.request("POST", POSTS, plan(text, seconds) | {"key": secrets.token_hex(16)})
    check(answer.status == 201, "schedule:", answer.status, answer.data)
    return json.loads(answer.data)["id"]


def scheduled():
    """The states of the posts that wait, by their text."""
    found = json.loads(mikao("schedule", "list", "--account", "bob@misskey.example:3000", "--json"))
    return {p["post"]["text"]: (p["state"], p["problem"] and p["problem"]["code"])
            for p in found["waiting"]}


def posted():
    return sorted(p["text"] for p in json.loads(fake("/test/written").data)["posts"])


def check_nothing_is_sent():
    """Waits until the scheduler has posted something that is due now."""
    before = posted()
    text = f"marker {len(before)}"
    mikao("schedule", "post", text, "--account", "bob@misskey.example:3000",
          "--at", time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()))
    wait_until(lambda: text in posted(), "the scheduler has looked", 30)
    check(posted() == sorted([*before, text]), "posted were", posted())


def check_bad_gateway(client):
    """What mikao says about a failed server reaches the browser."""
    step("errors with a body")
    fake("/test/down", down="true")
    answer = client.request("POST", "/api/v1/me/miauth", {"server": "http://misskey.example:3000"})
    fake("/test/down", down="false")
    check(answer.status == 503, "expected 503:", answer.status, answer.data)
    check(b"server_unavailable" in answer.data, "the body was replaced:", answer.data)


def check_renderer(client):
    """An endless loop in the renderer ends by itself."""
    step("a renderer that hangs")
    name = container("renderer")
    before = inspect(name)
    # Through the debugger, since nothing in the renderer does this.
    program = """
        const fs = require("node:fs");
        const pid = fs.readdirSync("/proc").find((name) => /^\\d+$/.test(name) &&
          fs.readFileSync(`/proc/${name}/cmdline`, "latin1") === "node\\0/renderer.js\\0");
        process._debugProcess(Number(pid));
        const attach = async () => {
          const [target] = await (await fetch("http://127.0.0.1:9229/json")).json();
          const socket = new WebSocket(target.webSocketDebuggerUrl);
          socket.onopen = () => {
            socket.send(JSON.stringify({ id: 1, method: "Runtime.evaluate",
              params: { expression: "setTimeout(() => { for (;;); }, 50), 1" } }));
          };
          socket.onmessage = () => process.exit(0);
        };
        const retry = () => attach().catch(() => setTimeout(retry, 100));
        retry();"""
    compose("exec", "-T", "renderer", "node", "-e", program, timeout=20)
    began = time.monotonic()

    def rendered():
        answer = client.request("GET", "/")
        check(answer.status == 200, "without the renderer:", answer.status)
        return b"<h1>" in answer.data

    wait_until(lambda: not rendered(), "the renderer hangs", 5)
    wait_until(lambda: inspect(name)["RestartCount"] > before["RestartCount"],
               "the renderer restarts", 40)
    step(f"  restarted after {time.monotonic() - began:.0f}s")
    wait_until(rendered, "pages are rendered again")


def check_failed_migration(client):
    """If the first new migration fails, the running mikao stays."""
    step("a migration that fails")
    keep_logs()
    last = sql("SELECT max(version_id) FROM goose_db_version")
    sql(f"DELETE FROM goose_db_version WHERE version_id = {last}")
    before = container("mikao")
    printed = compose("up", "--detach", "--wait", fails=True)
    check("migrate" in printed, printed)
    check(container("mikao") == before, "mikao was replaced")
    check(client.request("GET", "/").status == 200, "mikao is down")
    # The script takes mikao down, and tells how to go back.
    version = mikao("version").split()[1]
    printed = script("upgrade.sh", installation, backups, fails=True, timeout=600)
    backup = re.search(r"the backup is (\S+)", printed)[1]
    check(f"restore.sh {installation} {backup}" in printed, printed)
    check(f"from before ({version})" in printed, printed)
    sql(f"INSERT INTO goose_db_version (version_id, is_applied) VALUES ({last}, true)")
    time.sleep(1)  # The names of backups have seconds.
    printed = script("upgrade.sh", installation, backups, timeout=600)
    check("upgrade: done" in printed, printed)
    client.https = port("caddy", "443")  # Docker has picked another.
    check(client.request("GET", "/").status == 200, "mikao is down after the upgrade")


def check_backup(client):
    step("backup.sh and drill.sh")
    protect("alice")
    script("backup.sh", installation, installation / "secrets/key/backups", fails=True)
    time.sleep(1)
    planned = {text: schedule(client, text, seconds) for text, seconds in (
        ("in between", 60), ("sent earlier", 3600), ("cancelled", 3600), ("untouched", 7200))}
    backup = pathlib.Path(script("backup.sh", installation, backups, merge=False).strip())
    check(posted() == [], "the backup came too late:", posted())
    answer = client.request("PUT", f"{POSTS}/{planned['sent earlier']}",
                            plan("sent earlier", 0) | {"version": 1})
    check(answer.status == 200, "change:", answer.status, answer.data)
    answer = client.request("DELETE", f"{POSTS}/{planned['cancelled']}?version=1")
    check(answer.status == 200, "cancel:", answer.status, answer.data)
    check(backup.stat().st_mode & 0o777 == 0o600, "others can read the backup")
    printed = script("drill.sh", installation, backup)
    check("passed; the backup has 2 users and 1 connections" in printed, printed)

    # It notices what cannot be decrypted, also of an application.
    add_application("mikao")
    time.sleep(1)  # The names of backups have seconds.
    damaged = script("backup.sh", installation, backups, merge=False).strip()
    script("drill.sh", installation, damaged, fails=True)
    sql("DELETE FROM oauth_apps")

    # Without the right key file it must not pass.
    key = installation / "secrets/key/mikao.key"
    original = key.read_bytes()
    key.unlink()
    compose("run", "--rm", "--no-deps", "tool", "key", "create")
    check("lacks these keys" in script("drill.sh", installation, backup, fails=True), "drill")
    check("lacks these keys" in script("restore.sh", "--yes", installation, backup, fails=True),
          "restore")
    key.write_bytes(original)
    broken = work / "broken.dump"
    broken.write_bytes(backup.read_bytes()[:-2000])
    script("restore.sh", "--yes", installation, broken, fails=True)
    check(client.request("GET", "/").status == 200, "a failed restore took mikao down")
    left = run("docker", "ps", "--all", "--quiet", "--filter", "name=mikao-drill-")
    check(not left, "the drill left containers")
    check(sql("SELECT count(*) FROM pg_database WHERE datname LIKE 'mikao%'") == "1",
          "a failed restore left a database")

    # Somebody uses the database at the moment it would be replaced.
    user = subprocess.Popen(
        ["docker", "compose", "exec", "-T", "postgres", "psql", "--username=postgres",
         "--dbname=mikao", "--command=SELECT pg_sleep(300)"],
        cwd=installation, env=environment, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
        stderr=subprocess.DEVNULL)
    busy = "FROM pg_stat_activity WHERE query LIKE 'SELECT pg_sleep%'"
    wait_until(lambda: sql(f"SELECT count(*) {busy}") == "1", "the database is in use")
    printed = script("restore.sh", "--yes", installation, backup, fails=True, timeout=600)
    check("is being accessed" in printed and "as it was" in printed, printed)
    wait_until(lambda: client.request("GET", "/").status == 200, "mikao is back", 30)
    sql(f"SELECT pg_terminate_backend(pid) {busy}")
    user.wait(timeout=20)

    wait_until(lambda: posted() == ["in between", "sent earlier"], "posts are sent", 120)
    check(scheduled() == {"untouched": ("pending", None)}, scheduled())

    # The key file is lost: everything comes back but the access tokens.
    key.unlink()
    compose("run", "--rm", "--no-deps", "tool", "key", "create")
    keep_logs()
    script("restore.sh", "--yes", "--abandon-keys", installation, backup, timeout=600)
    client.https = port("caddy", "443")
    client.log_in("bob")
    shown = json.loads(mikao("account", "show", "bob@misskey.example:3000", "--json"))
    check(shown["state"] == "invalid", "without its key the connection is", shown["state"])
    # The app has stopped working, but not the need for a second step.
    app = APPS["alice"]
    check_code("code_required")
    check_code("wrong_code", code=app.code())
    check_code(200, code=app.recovery[0])
    check_code("wrong_code", code=app.recovery[0])
    # The database that was replaced has told what has happened since.
    unknown = ("unknown", "restored")
    check(scheduled() == {"in between": unknown, "sent earlier": unknown, "cancelled": unknown,
                          "untouched": ("pending", None)}, scheduled())
    key.write_bytes(original)

    # That was a mistake: the database from before is still there.
    add_application("mikao_replaced")
    before = work / "before.dump"
    with before.open("wb") as file:
        subprocess.run(["docker", "compose", "exec", "-T", "--user", "postgres", "postgres",
                        "pg_dump", "--username=postgres", "--format=custom", "mikao_replaced"],
                       cwd=installation, env=environment, stdin=subprocess.DEVNULL, stdout=file,
                       check=True, timeout=60)
    keep_logs()
    script("restore.sh", "--yes", installation, before, timeout=600)
    client.https = port("caddy", "443")
    shown = json.loads(mikao("account", "show", "bob@misskey.example:3000", "--json"))
    check(shown["state"] == "active", "going back, the connection is", shown["state"])
    check(sql("SELECT count(*) FROM oauth_apps") == "1", "the application is lost")
    check(sql("SELECT count(*) FROM oauth_approvals") == "0", "an old approval is still good")
    sql("DELETE FROM oauth_apps")
    check_code(204, code=app.code())
    check(scheduled() == {"untouched": ("pending", None)}, scheduled())
    check_nothing_is_sent()
    compose("exec", "-T", "--user", "postgres", "postgres",
            "dropdb", "--username=postgres", "mikao_replaced")
    return backup


def add_application(database):
    """Adds an application at a Mastodon server, with a damaged secret, and an approval."""
    key = json.loads(mikao("key", "list", "--json"))["items"][0]["id"]
    sql(f"""WITH app AS (
        INSERT INTO oauth_apps (id, owner_id, origin, callback, scopes, client_id, encrypted_secret, encryption_key_id)
        SELECT gen_random_uuid(), id, 'https://mastodon.example', '', '', '', '', '{key}' FROM users LIMIT 1
        RETURNING id, owner_id)
        INSERT INTO oauth_approvals (state_hash, owner_id, app_id, encrypted_verifier, encryption_key_id, expires_at)
        SELECT '', owner_id, id, '', '{key}', now() + interval '1 day' FROM app""", database)


def keep_logs():
    """Collects what the containers have logged before they go."""
    with (work / "logs").open("a") as file:
        file.write(compose("logs", "--no-color"))


def check_logs(secrets_):
    step("logs")
    keep_logs()
    logs = (work / "logs").read_text()
    for secret in secrets_:
        check(secret not in logs, "a log has a secret:",
              *[line for line in logs.splitlines() if secret in line][:3])
    # The requests are there, or the check above would prove nothing.
    check(f'"uri":"{RETURN_PAGE}"' in logs, "the return page is not in the log")
    check('"status":502' in logs, "the failed request is not in the log")
    check('"level":"error"' in logs, "Caddy logged no error")
    check("acme-v02" not in logs and "zerossl" not in logs.lower(),
          "Caddy asked a public authority")


def check_stub(client):
    """What mikao cannot show: WebSockets, and that nobody answers."""
    step("errors about requests, and WebSockets")
    compose("stop", "mikao")
    answer = client.request("GET", f"{RETURN_PAGE}?session={MARKER}",
                            headers={"Referer": f"https://misskey.example/{MARKER}"})
    check(answer.status == 502, "without mikao:", answer.status)
    compose("rm", "--force", "mikao")
    net = re.search(r"^MIKAO_NET=(.*)$", (installation / ".env").read_text(), re.M)[1]
    program = """
        const server = require("node:http").createServer();
        server.on("upgrade", (request, socket) => {
          socket.write("HTTP/1.1 101 Switching Protocols\\r\\n" +
            "Upgrade: websocket\\r\\nConnection: Upgrade\\r\\n\\r\\n");
          socket.on("data", (data) => socket.write(data));
          socket.on("end", () => socket.end());
        });
        server.listen(8080);"""
    run("docker", "run", "--detach", "--rm", "--init", "--memory", "128m", "--name", STUB,
        "--network", f"{PROJECT}_proxy", "--ip", f"{net}.3", "--network-alias", "mikao",
        f"{PROJECT}-renderer", "node", "-e", program)

    def upgrade():
        with client.socket() as connection:
            connection.sendall(
                f"GET /ws?{MARKER} HTTP/1.1\r\nHost: {HOST}\r\nUpgrade: websocket\r\n"
                "Connection: Upgrade\r\nSec-WebSocket-Version: 13\r\n"
                "Sec-WebSocket-Key: AAAAAAAAAAAAAAAAAAAAAA==\r\n\r\n".encode())
            answer = b""
            while b"\r\n\r\n" not in answer:
                part = connection.recv(4096)
                if not part:
                    break
                answer += part
            if b" 101 " not in answer.split(b"\r\n")[0]:
                return False
            for text in (b"one", b"two"):  # Both ways, at once and not at the end.
                connection.sendall(text)
                echo = b""
                while len(echo) < len(text):  # It may come in parts.
                    part = connection.recv(4096)
                    check(part, "the WebSocket ended after", echo)
                    echo += part
                check(echo == text, "the WebSocket does not echo:", echo)
            return True

    wait_until(upgrade, "a WebSocket gets through", 20)
    run("docker", "rm", "--force", STUB)


def check_own_proxy():
    """The other variant, behind the example for nginx."""
    step("behind nginx on the host")
    # Caddy's certificate serves nginx as well.
    issued = f"caddy:/data/caddy/certificates/local/{HOST}/{HOST}"
    compose("cp", f"{issued}.crt", work / "fullchain.pem")
    compose("cp", f"{issued}.key", work / "privkey.pem")
    authority = (work / "root.crt").read_text()
    run("docker", "rm", "--force", MISSKEY)  # Or its network would stay.
    compose("down")
    path = installation / ".env"
    path.write_text(path.read_text().replace("compose.caddy.yaml", "compose.port.yaml")
                    .replace(f":{TEST}/caddy.yaml", ""))
    compose("up", "--detach", "--wait", "--wait-timeout", "120")
    start_fake()
    published = inspect(container("mikao"))["HostConfig"]["PortBindings"]
    check([b["HostIp"] for b in published["8080/tcp"]] == ["127.0.0.1"], published)

    with socket.create_server(("127.0.0.1", 0)) as free:
        https = free.getsockname()[1]
    site = (PRODUCTION / "nginx.conf.example").read_text()
    for old, new, count in (
        ("listen 443 ssl;", f"listen 127.0.0.1:{https} ssl;", 1),
        ("    listen [::]:443 ssl;\n", "", 1),
        ("    listen 80;\n    listen [::]:80;\n", "    listen unix:/tmp/http;\n", 1),
        ("127.0.0.1:8080", f"127.0.0.1:{port('mikao', '8080')}", 2),
        ("/var/log/nginx/mikao.log", "/dev/stdout", 1),
    ):
        check(site.count(old) == count, "nginx.conf.example has changed:", old)
        site = site.replace(old, new)
    (work / "nginx.conf").write_text(
        "pid /tmp/nginx.pid;\nerror_log /dev/stderr;\nevents {}\nhttp {\n" + "".join(
            f"{kind}_temp_path /tmp/{kind};\n"
            for kind in ("client_body", "proxy", "fastcgi", "uwsgi", "scgi"))
        + site + "}\n")
    run("docker", "run", "--detach", "--name", NGINX, "--network", "host",
        "--user", f"{os.getuid()}:{os.getgid()}", "--memory", "64m",
        "--volume", f"{work}/nginx.conf:/etc/nginx/nginx.conf:ro",
        "--volume", f"{work}/fullchain.pem:/etc/ssl/{HOST}/fullchain.pem:ro",
        "--volume", f"{work}/privkey.pem:/etc/ssl/{HOST}/privkey.pem:ro",
        os.environ["NGINX_IMAGE"], "nginx", "-g", "daemon off;")

    client = Client(authority, https)

    def answers():
        with contextlib.suppress(OSError):
            return client.request("GET", "/").status == 200
        return False

    wait_until(answers, "nginx answers", 20)
    client.log_in("bob", {"X-Forwarded-For": "203.0.113.9"})
    check(last_login() == "127.0.0.1", "mikao saw", last_login())
    answer = client.request("GET", "/", headers={"Accept-Encoding": "gzip"})
    check(answer.getheader("Content-Encoding") == "gzip", "nginx does not compress")
    check(answer.getheader("Strict-Transport-Security"), "nginx sends no HSTS")
    check_bad_gateway(client)
    # This fake server is new and knows no keys, but mikao has to say so.
    answer = upload(client)
    check(b"key_refused" in answer.data, "upload:", answer.status, answer.data)
    # For the same reason it closes the stream, with the code 4403.
    check_stream(client, b"\x88\x02" + (4403).to_bytes(2, "big"))
    path = f"{RETURN_PAGE}?session={MARKER}"
    check(client.request("GET", path).status == 200, "return page")
    compose("stop", "mikao")
    check(client.request("GET", path).status == 502, "without mikao")
    logs = run("docker", "logs", NGINX)
    check(MARKER not in logs, "nginx logs the secret:", logs)
    check(f"GET {RETURN_PAGE} 502" in logs, "nginx logs no requests:", logs)


def restore_on_fresh_host(client, backup):
    """The host is lost, but neither the key file nor the backup."""
    step("restore on a fresh host")
    keep_logs()
    key = (installation / "secrets/key/mikao.key").read_bytes()
    password = (installation / "secrets/database-password").read_text()
    compose("rm", "--stop", "--force", "caddy", "mikao", "migrate", "renderer", "postgres", "redis")
    run("docker", "volume", "rm", f"{PROJECT}_postgres", f"{PROJECT}_caddy")
    run("docker", "network", "rm", f"{PROJECT}_proxy")
    shutil.rmtree(installation)

    (installation / "secrets/key").mkdir(parents=True)
    copy = installation / "secrets/key/mikao.key"
    copy.write_bytes(key)
    copy.chmod(0o600)
    script("init.sh", installation, HOST, timeout=900)
    check(copy.read_bytes() == key, "init.sh replaced the key")
    check((installation / "secrets/database-password").read_text() != password, "same password")
    use_files("compose.yaml", "caddy.yaml")
    script("restore.sh", "--yes", installation, backup, timeout=600)

    old_session = client.cookies
    client = new_client()
    client.cookies = old_session
    answer = client.request("GET", "/settings/connections")
    check(answer.status == 303, "a session has survived the restore:", answer.status)
    for name in PASSWORDS:
        client.log_in(name)
    # It was used since the backup, as docs/setup.md warns.
    check_code(200, code=APPS["alice"].recovery[0])
    answer = client.request("GET", "/settings/connections")
    check(b"misskey.example" in answer.data, "the page does not show the connection")
    check_connection()
    # Here nobody knows what has happened since the backup.
    check(scheduled() == dict.fromkeys(
        ("in between", "sent earlier", "cancelled", "untouched"), ("unknown", "restored")), scheduled())
    check_nothing_is_sent()
    return client


def check_new_secrets(client):
    step("a new key and a new database password")
    keep_logs()
    listed = compose("run", "--rm", "-T", "tool", "key", "list", merge=False)
    old = re.search(r"^(\S+) +current +1 +1 +0$", listed, re.M)[1]
    compose("run", "--rm", "-T", "tool", "key", "add")
    compose("run", "--rm", "-T", "tool", "key", "rotate")
    key = installation / "secrets/key/mikao.key"
    key.write_text("".join(line for line in key.read_text().splitlines(keepends=True)
                           if not line.startswith(old)))
    check_connection()  # By the server's container, which has not restarted.

    (installation / "secrets/database-password").unlink()
    script("init.sh", installation, HOST, timeout=900)
    compose("up", "--detach", "--wait", "--force-recreate", "postgres")
    compose("exec", "-T", "postgres", "psql", "--username=postgres", stdin="""
        \\set password `cat /run/secrets/database-password`
        ALTER ROLE mikao PASSWORD :'password';""")
    compose("up", "--detach", "--wait", "--force-recreate")
    client.https = port("caddy", "443")
    client.log_in("alice")
    check_connection()


def cleanup():
    label = f"label=com.docker.compose.project={PROJECT}"
    for kind, listing in (("container", ["--all"]), ("volume", []), ("network", [])):
        found = run("docker", kind, "ls", *listing, "--quiet", "--filter", label).split()
        if kind == "container":
            for name in (STUB, NGINX, MISSKEY):
                found += run("docker", "ps", "--all", "--quiet", "--filter", f"name={name}").split()
        if found:
            force = ["--force", "--volumes"] if kind == "container" else []
            # Compose labels images too, and containers inherit that.
            run("docker", kind, "rm", *force, *set(found))
    images = run("docker", "images", "--quiet", "--filter", f"reference={PROJECT}*").split()
    if images:
        run("docker", "rmi", "--force", *set(images))
    shutil.rmtree(work)


def test():
    install()
    client = new_client()
    check_containers()
    check_https(client)
    check_addresses()
    session = connect_account(client)
    check_bad_gateway(client)
    check_renderer(client)
    check_failed_migration(client)
    backup = check_backup(client)
    client = restore_on_fresh_host(client, backup)
    check_new_secrets(client)
    check_cli()  # Those before count what was posted.
    check_stub(client)
    app = APPS["alice"]
    check_logs([MARKER, session, *PASSWORDS.values(), app.secret, *app.recovery])
    check_own_proxy()


def main():
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))
    try:
        test()
    except BaseException:
        step("failed; what the containers have logged:")
        with contextlib.suppress(Exception):
            print(compose("logs", "--no-color", "--tail", "15"))
        raise
    finally:
        # A second Ctrl-C must not leave half of it.
        signal.signal(signal.SIGINT, signal.SIG_IGN)
        cleanup()
    step("passed")


if __name__ == "__main__":
    main()
