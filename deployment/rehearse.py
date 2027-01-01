"""Exercise a new isolated, synthetic Compose project on CI or a local engine."""
import argparse
import os
import socket
import subprocess
import re
import secrets
import tempfile
from pathlib import Path

import lifeos


def drill(state, rev):
    image = "lifeos-local:" + rev
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    config = dict(format=1, url="https://demo.example.org", database="ledger",
                  keys={k: secrets.token_hex(32) for k in lifeos.KEYS}, timezone="UTC", port=port,
                  options={}, addons=[], revision=rev, image=image)
    (state / "releases").mkdir()
    def isolated(data):
        stack = lifeos.Stack(state, data)
        stack.cmd += ["-f", "deployment/drill.yaml"]
        return stack

    first = isolated(config)
    lifeos.require(not lifeos.execute(["docker", "volume", "ls", "--filter",
                                        "label=com.docker.compose.project=" + first.project, "-q"]),
                   "Expected a new Compose project.")
    mismatch = secrets.token_hex(20)
    try:
        first.start_database()
        first.migrate()
        first.sql("CREATE TABLE restore_check(id int); INSERT INTO restore_check VALUES(42)")
        first.activate()
        candidate = isolated(dict(config, database=lifeos.candidate_database()))
        lifeos.cutover(first, candidate)
        lifeos.require(candidate.sql("SELECT id FROM restore_check") == "42", "Restored data missing.")
        # Force a revision mismatch after the new database has been migrated.
        lifeos.execute(["docker", "tag", image, "lifeos-local:" + mismatch])
        invalid = isolated(dict(config, revision=mismatch, image="lifeos-local:" + mismatch,
                                            database=lifeos.candidate_database()))
        try:
            lifeos.cutover(candidate, invalid)
        except lifeos.Problem as exc:
            lifeos.require(str(exc) == "Server revision check failed.", "Unexpected deployment failure.")
        else:
            raise RuntimeError("Revision mismatch was accepted.")
        lifeos.require(not (state / "switch.json").exists(), "Rollback incomplete.")
        candidate.activate()
        lifeos.require(candidate.sql("SELECT id FROM restore_check") == "42", "Rollback lost test data.")
    finally:
        first.dc("down", "--volumes")
        subprocess.run(["docker", "image", "rm", "lifeos-local:" + mismatch], check=False,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--local", action="store_true", help="Build from this checkout on a local Docker engine")
    local = parser.parse_args().local
    if local:
        endpoint = lifeos.execute(["docker", "context", "inspect", "--format", "{{.Endpoints.docker.Host}}"])
        lifeos.require(endpoint.startswith(("npipe://", "unix://")) and not os.getenv("DOCKER_HOST"),
                       "Select a local Docker context without DOCKER_HOST overrides.")
        commit = secrets.token_hex(20)
        subprocess.run(["docker", "build", "--build-arg", "REVISION=" + commit, "-t",
                        "lifeos-local:" + commit, "."], cwd=lifeos.ROOT, check=True, timeout=2400)
    else:
        commit = os.getenv("GITHUB_SHA", "")
        lifeos.require(os.getenv("GITHUB_ACTIONS") == "true" and re.fullmatch("[a-f0-9]{40}", commit),
                       "Use --local to run outside CI.")
        lifeos.execute(["docker", "tag", "lifeos-ci:" + commit, "lifeos-local:" + commit])
    try:
        with tempfile.TemporaryDirectory() as tmp:
            drill(Path(tmp), commit)
        print("Disposable install, restore and rollback passed.")
    finally:
        lifeos.execute(["docker", "image", "rm", "lifeos-local:" + commit])
