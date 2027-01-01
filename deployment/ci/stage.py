"""Compute the stage scope against deployed source, including previously failed merges."""
import re
import subprocess
from pathlib import Path

import release


def scope(paths, old, new):
    def maintenance(path):
        return (path.endswith(".md") or path.startswith((".github/", "deployment/ci/", "deployment/services/"))
                or path in {".gitignore", ".gitattributes", "AGENTS.md"}
                or (path.startswith("deployment/") and path.endswith((".py", ".yml", ".yaml"))))

    changed = old != new
    if any(not maintenance(p) or p.startswith(("app/", "backend/", "web/", "deployment/ci/legal/"))
           for p in paths) and not changed:
        raise ValueError("Bump the LifeOS version on dev before promoting application changes.")
    if changed and release.release_id("v"+new, "0"*40)["versionCode"] <= release.release_id("v"+old, "0"*40)["versionCode"]:
        raise ValueError("A release must increase the stable version.")
    return "v" + new if changed else ""


def version(text):
    match = re.search(r"^version: (\d+\.\d+\.\d+)\+\d+$", text, re.M)
    if not match:
        raise ValueError("Invalid app/pubspec.yaml version.")
    return match[1]


if __name__ == "__main__":
    def git(*args):
        return subprocess.check_output(["git", *args]).decode()

    base = "origin/main"
    old = version(git("show", base + ":app/pubspec.yaml"))
    new = version(Path("app/pubspec.yaml").read_text())
    paths = git("diff", "--name-only", "-z", base, "HEAD").split("\0")[:-1]
    print("tag=" + scope(paths, old, new))
