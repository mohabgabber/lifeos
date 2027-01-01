#!/usr/bin/env python3
"""LifeOS Compose operations. Python 3.10+, standard library, Linux host."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import socket
import ssl
import subprocess
import sys
import tempfile
import time
from urllib.parse import urlsplit
from zoneinfo import ZoneInfo, ZoneInfoNotFoundError

ROOT = Path(__file__).resolve().parents[1]
GIB = 1024**3
ADDONS = {"voice": ["deployment/voice.yaml"],
          "transcription": ["deployment/compose/journal.yaml", "deployment/whisper.yaml"],
          "media": ["deployment/compose/cinema.yaml", "deployment/compose/music.yaml"],
          "gateway": ["deployment/gateway.yaml"]}
OPTIONAL = {"LIFEOS_SOURCE_REPOSITORY", "LIFEOS_OFFICIAL_ORIGIN", "LIFEOS_ANDROID_PASSKEY_ORIGIN",
            "SMTP_ADDR", "SMTP_FROM", "SMTP_USER", "SMTP_PASSWORD", "TRUSTED_PROXY_CIDRS",
            "LIFEOS_SHIELD_ENDPOINT", "LIFEOS_SHIELD_PUBLIC_KEY",
            "LIFEOS_CF_ACCOUNT", "LIFEOS_CF_TOKEN", "LIFEOS_CF_FREE_ONLY"}
KEYS = ("LIFEOS_SECURITY_KEY", "SETUP_KEY", "POSTGRES_PASSWORD",
        "MUSIC_WORKER_KEY", "CINEMA_WORKER_KEY")


class Problem(Exception):
    pass


def require(check, why):
    if not check:
        raise Problem(why)


def origin(value):
    p = urlsplit(value)
    require(p.scheme == "https" and p.hostname and p.username is None and
            p.path in ("", "/") and not p.query and not p.fragment and
            not re.search(r"[\s\\$?#]", value) and p.port != 0,
            "Use a single HTTPS server address with no account, path, query or fragment.")
    return value.rstrip("/")


def profiles(profile, extra, omit):
    enabled = {"media", "voice", "transcription"} if profile == "full" else set()
    return sorted((enabled | set(extra)) - set(omit))


def validated(c):
    require(isinstance(c, dict) and c.get("format") == 1, "Unsupported installation format.")
    origin(c["url"])
    if c["timezone"] != "UTC":
        ZoneInfo(c["timezone"])
    require(isinstance(c["port"], int) and 1024 <= c["port"] <= 65535, "Choose a port from 1024 to 65535.")
    require(set(c["addons"]) <= ADDONS.keys(), "Unrecognized add-on.")
    require(re.fullmatch(r"ledger(_[a-f0-9]{16})?", c["database"]), "Invalid database name.")
    require(re.fullmatch(r"[a-f0-9]{40}", c["revision"]), "Expected a full Git commit ID.")
    require(c["image"] == "lifeos-local:" + c["revision"] or
            re.fullmatch(r"[a-z0-9][a-z0-9._:/-]{1,190}@sha256:[0-9a-f]{64}", c["image"]),
            "Use an immutable image digest, for example ghcr.io/owner/lifeos@sha256:…")
    require(set(c["keys"]) == set(KEYS) and
            all(re.fullmatch("[a-f0-9]{64}", k) for k in c["keys"].values()),
            "Invalid installation keys. Recover the original configuration from backup.")
    options = c["options"]
    require(set(options) <= OPTIONAL and all(isinstance(v, str) and not re.search(r"[\0\r\n]", v)
                                          for v in options.values()), "Invalid option in server settings.")
    if options.get("LIFEOS_SOURCE_REPOSITORY"):
        repo_url = urlsplit(options["LIFEOS_SOURCE_REPOSITORY"])
        require(repo_url.scheme == "https" and re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9.-]*", repo_url.netloc) and
                not repo_url.query and not repo_url.fragment and
                re.fullmatch(r"/[A-Za-z0-9_-]+/[A-Za-z0-9_-][A-Za-z0-9._-]*", repo_url.path)
                and not repo_url.path.endswith(".git") and
                not re.search(r"[\\\s$?#]", options["LIFEOS_SOURCE_REPOSITORY"]),
                "Set the public source URL without credentials, .git, /tree or a revision.")
    if options.get("LIFEOS_OFFICIAL_ORIGIN"):
        require(origin(options["LIFEOS_OFFICIAL_ORIGIN"]) == c["url"],
                "The official credential origin must match the public address.")
    if "gateway" in c["addons"]:
        require(options.get("LIFEOS_SHIELD_ENDPOINT") and options.get("LIFEOS_SHIELD_PUBLIC_KEY"),
                "Provide both Shield settings before connecting a gateway.")
    return c


def execute(args, *, env=None, stdin=None, stdout=None, timeout=180, hint="Check Docker and retry."):
    # Logs, host paths, server responses and private config must not leak to public CI.
    try:
        result = subprocess.run(args, cwd=ROOT, env=env, stdin=stdin or subprocess.DEVNULL,
                                stdout=stdout or subprocess.PIPE, stderr=subprocess.PIPE,
                                check=True, timeout=timeout)
    except (OSError, subprocess.SubprocessError):
        raise Problem(hint) from None
    if stdout is None:
        return result.stdout.decode("utf-8").strip()


def atomic(path, data):
    with tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", dir=path.parent, delete=False) as file:
        json.dump(data, file, indent=2, sort_keys=True)
        file.flush()
        os.fsync(file.fileno())
    os.replace(file.name, path)


def checksum(path):
    digest = hashlib.sha256()
    with path.open("rb") as file:
        for block in iter(lambda: file.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def verify(folder):
    manifest = json.loads((folder / "checksums.json").read_text())
    for name in ("server.json", "database.dump"):
        path = folder / name
        require(path.is_file() and not path.is_symlink() and path.stat().st_size and
                manifest.get(name) == checksum(path), "Incomplete or damaged backup. Check the source copy.")
    with (folder / "database.dump").open("rb") as file:
        require(file.read(5) == b"PGDMP", "Expected a PostgreSQL custom archive.")
    return validated(json.loads((folder / "server.json").read_text()))


def check_server(url):
    parsed = urlsplit(origin(url))
    try:
        with socket.create_connection((parsed.hostname, parsed.port or 443), timeout=6) as conn:
            with ssl.create_default_context().wrap_socket(conn, server_hostname=parsed.hostname):
                pass
    except socket.gaierror:
        raise Problem("Check DNS for the server name and retry.") from None
    except ssl.SSLError:
        raise Problem("Check the HTTPS certificate, chain and server name.") from None
    except OSError:
        raise Problem("Start the HTTPS reverse proxy and check port access before installing.") from None


def check_checkout(c):
    if c["image"].startswith("lifeos-local:"):
        require(execute(["git", "rev-parse", "HEAD"],
                        hint="Check out a release tag or supply its immutable image and revision.") == c["revision"],
                "Check out the backup's exact revision or supply its image digest.")
        require(not execute(["git", "status", "--porcelain", "--untracked-files=normal"]),
                "Build from a clean checkout or use an immutable image.")


def inspect_host(c, state, new):
    check_checkout(c)
    require(sys.platform.startswith("linux"), "Install on Linux with Docker Engine and Compose v2+.")
    execute(["docker", "compose", "version"], hint="Install Docker Compose v2+.")
    info = json.loads(execute(["docker", "info", "--format", "{{json .}}"],
                              hint="Start Docker and grant the operator local Docker access."))
    require(info["OSType"] == "linux", "Switch Docker to Linux containers.")
    high = bool(set(c["addons"]) - {"gateway"})
    require(info["MemTotal"] >= (4 if high else 1.5) * GIB,
            "Insufficient Docker memory. Increase the memory limit or select Core.")
    require(shutil.disk_usage(state).free >= (12 if high else 4) * GIB,
            "Free at least 4 GiB for Core or 12 GiB with workers, then retry.")
    if new:
        try:
            with socket.socket() as sock:
                sock.bind(("127.0.0.1", c["port"]))
        except OSError:
            raise Problem("Local port in use. Choose --port and adjust the reverse proxy.") from None
    if "gateway" in c["addons"]:
        require(all(Path("/run/lifeos-shield", d).is_dir() for d in ["control", "report"]),
                "Provision the local Shield control and report directories first.")
    check_server(c["url"])
    print("Docker, memory, disk, DNS and TLS checks passed.")


class Stack:
    def __init__(self, state, config):
        self.state = state
        self.c = c = validated(config)
        self.project = "lifeos-" + hashlib.sha256(str(state).encode()).hexdigest()[:12]
        self.env = {k: v for k, v in os.environ.items() if not k.startswith("COMPOSE_") and k not in OPTIONAL}
        self.env.update(c["keys"], COMPOSE_DISABLE_ENV_FILE="1", PUBLIC_URL=c["url"],
                        LIFEOS_DATABASE=c["database"], LIFEOS_TIMEZONE=c["timezone"],
                        LIFEOS_PORT=str(c["port"]), LIFEOS_IMAGE=c["image"],
                        LIFEOS_STATE=str(state), LIFEOS_PROJECT=self.project)
        self.env.update(c["options"])
        self.cmd = ["docker", "compose", "--project-directory", str(ROOT), "-p", self.project,
                    "-f", "deployment/core.yaml"]
        for addon in c["addons"]:
            for filename in ADDONS[addon]:
                self.cmd += ["-f", filename]

    def dc(self, *args, **kw):
        return execute(self.cmd + list(args), env=self.env, **kw)

    def db(self, *args, **kw):
        return self.dc("exec", "-T", "db", *args, timeout=7200, **kw)

    def sql(self, statement):
        return self.db("psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-U", "ledger",
                       "-d", self.c["database"], "-c", statement,
                       hint="Database check failed. Check local service status.")

    def prepare(self, build=True):
        self.dc("config", "--quiet", hint="Review Compose configuration and required settings.")
        if self.c["image"].startswith("lifeos-local:"):
            if build:
                check_checkout(self.c)
                print("Building LifeOS from the checked-out commit…", flush=True)
                execute(["docker", "build", "--build-arg", "REVISION=" + self.c["revision"],
                         "-t", self.c["image"], "."], timeout=3600, stdout=subprocess.DEVNULL,
                        hint="Server build failed. Check Docker storage and registry access.")
        else:
            execute(["docker", "pull", self.c["image"]], timeout=1200, stdout=subprocess.DEVNULL,
                    hint="Cannot pull the exact release digest. Check registry access.")
        if set(self.c["addons"]) - {"gateway"}:
            print("Preparing optional workers and model downloads…", flush=True)
            self.dc("build", timeout=5400, stdout=subprocess.DEVNULL,
                    hint="Worker build failed. Check space, model availability and checksums.")

    def start_database(self):
        self.dc("up", "-d", "--wait", "--wait-timeout", "120", "db", timeout=600,
                hint="PostgreSQL did not become ready. Check local Docker logs and volume permissions.")

    def restore_database(self, source):
        # Always an empty, randomly named database. Never replace an existing database.
        self.db("createdb", "-U", "ledger", self.c["database"], hint="Could not allocate the staging database.")
        with (source / "database.dump").open("rb") as stream:
            self.db("pg_restore", "-U", "ledger", "--exit-on-error", "--single-transaction",
                    "--no-owner", "--no-privileges", "-d", self.c["database"], stdin=stream,
                    hint="Staging restore failed. Check available space and the backup.")

    def migrate(self):
        with tempfile.TemporaryFile(dir=self.state) as stream:
            self.dc("run", "--rm", "--no-deps", "-T", "app", "migration-sql", stdout=stream,
                    hint="Cannot extract the selected image's migration plan.")
            require(stream.tell() > 0, "Image returned an empty migration plan.")
            stream.seek(0)
            self.db("psql", "-Xq", "-v", "ON_ERROR_STOP=1", "-U", "ledger", "-d",
                    self.c["database"], stdin=stream, stdout=subprocess.DEVNULL,
                    hint="The database migration failed. Review schema compatibility.")

    def activate(self):
        self.dc("up", "-d", "--no-build", "--remove-orphans", "--wait", "--wait-timeout", "180",
                timeout=300, hint="Service failed to start. Inspect local health and resource limits.")
        result = json.loads(self.dc("exec", "-T", "app", "curl", "-fsS", "--max-time", "5",
                                    "http://127.0.0.1:8080/api/health", hint="API health check failed."))
        require(result.get("ok") is True and result.get("revision") == self.c["revision"],
                "Server revision check failed.")
        require(self.sql("SELECT to_regclass('public.members') IS NOT NULL") == "t",
                "Expected schema missing after migration.")

    def backup(self, folder):
        require(not folder.resolve().is_relative_to(ROOT), "Store private backups outside the checkout.")
        require(not folder.exists(), "Choose a new, empty backup destination.")
        folder.parent.mkdir(parents=True, exist_ok=True)
        size = int(self.sql("SELECT pg_database_size(current_database())"))
        require(shutil.disk_usage(folder.parent).free >= size + GIB,
                "Insufficient backup disk space. Use another destination.")
        with tempfile.TemporaryDirectory(dir=folder.parent) as scratch:
            tmp = Path(scratch)
            atomic(tmp / "server.json", self.c)
            with (tmp / "database.dump").open("xb") as stream:
                self.db("pg_dump", "-Fc", "--no-owner", "--no-privileges", "-U", "ledger",
                        self.c["database"], stdout=stream, hint="Database backup failed. Check disk space.")
            atomic(tmp / "checksums.json", {f.name: checksum(f) for f in tmp.iterdir()})
            verify(tmp)
            tmp.rename(folder)
        print("Private database and configuration backup verified.")

    def report(self):
        services = []
        for line in self.dc("ps", "--all", "--format", "json").splitlines():
            data = json.loads(line)
            for row in data if isinstance(data, list) else [data]:
                name = row.get("Service")
                if name in {"app", "db", "diary-stt", "narration", "audio-encoder", "encoder"}:
                    services.append({"name": name, "running": row["State"] == "running",
                                     "health": row.get("Health") if row.get("Health") in
                                     ("healthy", "unhealthy", "starting") else "unreported"})
        free = shutil.disk_usage(self.state).free
        report = {"freeGiB": round(free / GIB, 1), "lowStorage": free < 4 * GIB,
                  "services": services, "load1m": round(os.getloadavg()[0], 2),
                  "cores": os.cpu_count(), "usage": []}
        for line in execute(["docker", "stats", "--no-stream", "--format", "{{json .}}"]).splitlines():
            row = json.loads(line)
            for item in services:
                if row["Name"].startswith(self.project + "-" + item["name"] + "-"):
                    report["usage"].append({"service": item["name"], "cpu": row["CPUPerc"],
                                            "memory": row["MemUsage"]})
        return report


def candidate_database():
    return "ledger_" + secrets.token_hex(8)


def release(image, revision):
    if image:
        require(revision and "@sha256:" in image, "Supply --image by digest and --revision as the full commit.")
        return {"image": image, "revision": revision}
    require(not revision, "Use --revision with an immutable --image only.")
    rev = execute(["git", "rev-parse", "HEAD"], hint="Check out a release tag or supply --image and --revision.")
    return {"image": "lifeos-local:" + rev, "revision": rev}


def cutover(active, target, manual=False):
    state = active.state
    snapshot = state / "recovery" / (time.strftime("%Y%m%dT%H%M%S") + "-" + secrets.token_hex(3))
    if not manual:
        size = int(active.sql("SELECT pg_database_size(current_database())"))
        space = active.db("df", "-Pk", "/var/lib/postgresql/data").splitlines()[-1].split()
        require(int(space[3]) * 1024 >= size * 2 + GIB and
                shutil.disk_usage(state).free >= size * 3 + GIB,
                "Insufficient room for rollback and staging. Free space before updating.")
    # A durable marker lets an interrupted run recover without guessing which database to serve.
    marker = state / "switch.json"
    atomic(marker, active.c)
    try:
        active.dc("stop", "app")
        active.backup(snapshot)
        if not manual:
            target.restore_database(snapshot)
            target.migrate()
        target.activate()
        atomic(state / "previous.json", active.c)
        atomic(state / "server.json", target.c)
    except (Exception, KeyboardInterrupt):
        print("Switch failed. Recovering the prior application and database…", file=sys.stderr)
        active.activate()
        atomic(state / "server.json", active.c)
        marker.unlink()
        raise
    marker.unlink()
    print("Healthy release verified. Previous database and backup retained locally.")


def read_options(path):
    if not path:
        return {}
    require(path.is_file() and (path.stat().st_mode & 0o077) == 0,
            "Use a private JSON file with mode 600 for --options.")
    options = json.loads(path.read_text())
    require(isinstance(options, dict), "Options must be a JSON object.")
    return options


def dispatch(args, state):
    cmd = args.command
    current = state / "server.json"
    marker = state / "switch.json"
    if marker.exists():
        require(cmd == "recover", "Unfinished update. Run recover before continuing.")
        previous = Stack(state, json.loads(marker.read_text()))
        previous.activate()
        atomic(current, previous.c)
        marker.unlink()
        print("Prior deployment recovered.")
        return
    require(cmd != "recover", "No interrupted update to recover.")
    if cmd in ("install", "restore", "doctor"):
        if cmd != "doctor":
            require(not current.exists(), "This installation already exists. Use update or select an empty --state.")
        pending = state / "bootstrap.json"
        snapshot = None
        staged = False
        if cmd == "restore":
            config = verify(args.backup)
            snapshot = checksum(args.backup / "checksums.json")
            if args.port is not None:
                config["port"] = args.port
            config["database"] = candidate_database()
            if args.url and origin(args.url) != config["url"]:
                config["url"] = origin(args.url)
                config["options"].pop("LIFEOS_OFFICIAL_ORIGIN", None)
            if args.image:
                require(args.revision == config["revision"], "Restore the same revision before upgrading.")
                config.update(release(args.image, args.revision))
        elif cmd == "doctor" and current.exists():
            config = json.loads(current.read_text())
        else:
            require(args.url, "Enter the public HTTPS address with --url.")
            config = dict(format=1, url=origin(args.url), database="ledger",
                          keys={name: secrets.token_hex(32) for name in KEYS},
                          timezone=args.timezone, port=args.port,
                          options=read_options(args.options),
                          addons=profiles(args.profile, args.enable, args.disable),
                          **release(args.image, args.revision))
        if pending.exists():
            unfinished = json.loads(pending.read_text())
            require(cmd == unfinished["command"] or cmd == "doctor", "Resume the original setup command.")
            if cmd == "restore":
                require(snapshot == unfinished.get("snapshot"), "Resume with the original backup.")
                if unfinished.get("staged"):
                    staged = True
                    config["database"] = unfinished["config"]["database"]
                    require(config == unfinished["config"], "Resume with the original restore options.")
            else:
                config["keys"] = unfinished["config"]["keys"]
        stack = Stack(state, config)
        inspect_host(config, state, not current.exists() and not pending.exists())
        if cmd == "doctor":
            stack.dc("config", "--quiet")
            return
        if not pending.exists():
            existing = execute(["docker", "volume", "ls", "--filter",
                                "label=com.docker.compose.project=" + stack.project, "-q"])
            require(not existing, "An existing volume belongs to this path. Recover its matching configuration.")
        startup = {"command": cmd, "config": config, "snapshot": snapshot, "staged": staged}
        atomic(pending, startup)
        stack.prepare()
        stack.start_database()
        if cmd == "restore" and not staged:
            stack.restore_database(args.backup)
            atomic(pending, dict(startup, staged=True))
        stack.migrate()
        stack.activate()
        atomic(current, config)
        pending.unlink()
        print("LifeOS is healthy. Connect a client to your HTTPS address.")
        if cmd == "install":
            print("Use the owner-key command from a private terminal to set up the first household.")
        return

    require(current.exists(), "Run install first or select an existing installation with --state.")
    stack = Stack(state, json.loads(current.read_text()))
    if cmd == "owner-key":
        require(sys.stdout.isatty(), "Only display this key in a private terminal.")
        status = json.loads(stack.dc("exec", "-T", "app", "curl", "-fsS",
                                     "http://127.0.0.1:8080/api/status"))
        require(status["fresh"] is True, "Setup is closed. Sign in to the existing household.")
        print(stack.c["keys"]["SETUP_KEY"])
    elif cmd == "backup":
        stack.backup(args.backup)
    elif cmd == "status":
        print(json.dumps(stack.report(), indent=2))
    elif cmd == "rollback":
        require(args.confirm, "Rollback reverts to the pre-update data. Review intervening changes and use --confirm.")
        previous = state / "previous.json"
        require(previous.exists(), "No prior release saved.")
        target = Stack(state, json.loads(previous.read_text()))
        target.sql("SELECT 1")
        cutover(stack, target, manual=True)
    elif cmd == "update":
        proposed = dict(stack.c, **release(args.image, args.revision))
        if args.options:
            proposed["options"] = read_options(args.options)
        if args.profile is not None:
            proposed["addons"] = profiles(args.profile, args.enable, args.disable)
        else:
            proposed["addons"] = sorted((set(stack.c["addons"]) | set(args.enable)) - set(args.disable))
        if proposed == stack.c:
            print("Already on the requested release.")
            return
        proposed["database"] = candidate_database()
        target = Stack(state, proposed)
        inspect_host(proposed, state, False)
        target.prepare()
        cutover(stack, target)


def parser():
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument("--state", type=Path, default=Path.home() / ".local/state/lifeos")
    commands = cli.add_subparsers(dest="command", required=True)
    for command in ("install", "doctor", "update", "restore", "backup", "verify",
                    "rollback", "recover", "status", "owner-key"):
        sub = commands.add_parser(command)
        if command in ("install", "doctor", "update", "restore"):
            sub.add_argument("--image")
            sub.add_argument("--revision")
        if command in ("install", "doctor", "restore"):
            sub.add_argument("--url")
        if command in ("install", "doctor", "update"):
            sub.add_argument("--profile", choices=["core", "full"], default=None if command == "update" else "core")
            sub.add_argument("--options", type=Path)
            for item in ("--enable", "--disable"):
                sub.add_argument(item, action="append", default=[], choices=sorted(ADDONS))
        if command in ("install", "doctor"):
            sub.add_argument("--port", type=int, default=8080)
            sub.add_argument("--timezone", default="UTC")
        if command == "restore":
            sub.add_argument("--port", type=int, help="New host loopback port. Defaults to the backed-up port.")
        if command in ("restore", "backup", "verify"):
            sub.add_argument("backup", type=Path)
        if command == "rollback":
            sub.add_argument("--confirm", action="store_true")
    return cli


def main():
    args = parser().parse_args()
    if args.command == "verify":
        verify(args.backup)
        print("Backup integrity verified. Test a restore before relying on this archive.")
        return
    require(sys.platform.startswith("linux"), "Run this command on a Linux Docker host.")
    import fcntl
    require(not os.getenv("DOCKER_HOST") and
            execute(["docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}"],
                    hint="Install Docker and select a local Linux context.").startswith("unix://"),
            "Select a local Docker context and unset DOCKER_HOST before managing an installation.")
    os.umask(0o077)
    state = args.state.resolve()
    require(not state.is_relative_to(ROOT), "Choose a private --state directory outside the checkout.")
    state.mkdir(parents=True, exist_ok=True)
    require(state.stat().st_uid == os.getuid() and not state.stat().st_mode & 0o077,
            "Use a private state directory owned by this account with permissions 700.")
    (state / "releases").mkdir(mode=0o755, exist_ok=True)
    (state / "releases").chmod(0o755)
    with (state / "lock").open("a") as lock:
        try:
            fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        except BlockingIOError:
            raise Problem("Another operation is in progress. Retry when it completes.") from None
        dispatch(args, state)


if __name__ == "__main__":
    try:
        main()
    except Problem as error:
        sys.exit(str(error))
    except ZoneInfoNotFoundError:
        sys.exit("Unknown timezone. Check the host tzdata package and timezone name.")
    except (OSError, ValueError, TypeError, KeyError, IndexError):
        sys.exit("Check private configuration, backup files, free space and permissions.")
