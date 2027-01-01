"""Validate notices and print a public source URL only on explicit release checks."""
import argparse
import os
from pathlib import Path
import re
import sys
import urllib.request

ROOT = Path(__file__).resolve().parents[2]


def notices(root):
    license_text = (root / "LICENSE").read_text(encoding="utf-8")
    readme = (root / "README.md").read_text(encoding="utf-8")
    notice = readme.partition("\n## Copyright notice\n\n")[2]
    for name, canonical in (("LICENSE", license_text), ("NOTICE", notice)):
        if "Copyright owner: Mohab Gabber" not in canonical or "mohab.gabber@aktyvus.org" not in canonical:
            raise ValueError(f"Missing owner or contact in {name}")
        if (root / "app/assets/legal" / name).read_text(encoding="utf-8") != canonical:
            raise ValueError(f"Bundled {name} differs from the source")
    for name in ("web/downloads.html", "backend/extension/daily/picker.html"):
        if (root / name).read_text(encoding="utf-8").count("<!-- lifeos-source -->") != 1:
            raise ValueError(f"Missing or duplicated source marker in {name}")


def source_link(env, fetch):
    # Never infer or publish local Git remotes. GitHub supplies these trusted
    # workflow fields and the visibility flag comes from the event context.
    repo = env.get("GITHUB_REPOSITORY", "")
    sha = env.get("GITHUB_SHA", "")
    if (env.get("PUBLIC_SOURCE") != "true" or
            not re.fullmatch(r"[A-Za-z0-9_-]+/[A-Za-z0-9_-][A-Za-z0-9_.-]*", repo) or
            repo.endswith(".git") or not re.fullmatch("[0-9a-f]{40}", sha)):
        raise ValueError("Public release requires a public repository and exact commit")
    prefix = f"https://raw.githubusercontent.com/{repo}/{sha}/"
    for name in ("LICENSE", "README.md"):
        expected = (ROOT / name).read_bytes().replace(b"\r\n", b"\n")
        # No authenticated fallback. A private repository is never eligible.
        with fetch(prefix + name, timeout=15) as response:
            if response.geturl() != prefix + name or response.read(2 * len(expected) + 1).replace(b"\r\n", b"\n") != expected:
                raise ValueError(f"Missing or mismatched public {name}")
    return f"https://github.com/{repo}/tree/{sha}"


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--public", action="store_true")
    args = parser.parse_args()
    notices(ROOT)
    if args.public:
        print(source_link(os.environ, urllib.request.urlopen))


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError) as error:
        sys.exit(f"Source check failed. {error}")
