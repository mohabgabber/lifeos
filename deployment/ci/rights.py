"""Generate public attribution evidence from local packages, without fetching or building."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
from urllib.parse import urlsplit
from urllib.request import url2pathname

ROOT = Path(__file__).resolve().parents[2]
APP = ROOT / "app"
LEGAL = Path(__file__).resolve().parent / "legal"


def text(p):
    return p.read_text(encoding="utf-8-sig")


def digest(data):
    return hashlib.sha256(data).hexdigest()


def normalized(path):
    data = path.read_bytes()
    if path.suffix.lower() in {".json", ".md", ".txt", ".js", ".html", ".css", ".mjs",
                               ".mts", ".svg", ".xml", ".go", ".py", ".sh", ".yaml", ""}:
        data = data.replace(b"\r\n", b"\n")
    return data


def pubpath(uri):
    location = urlsplit(uri)
    if location.scheme != "file" or location.netloc:
        raise ValueError("Expected local SDK or package metadata.")
    return Path(url2pathname(location.path))


def packages():
    # go env is a metadata lookup. Disable module and toolchain downloads.
    env = dict(os.environ, GOPROXY="off", GOTOOLCHAIN="local", GOSUMDB="off")
    paths = json.loads(subprocess.check_output(
        ["go", "env", "-json", "GOMODCACHE", "GOROOT", "GOVERSION"], env=env, cwd=ROOT))
    yield ("go-sdk", "Go", paths["GOVERSION"], "toolchain", "https://go.dev/dl/", None, Path(paths["GOROOT"]))
    hashes = {tuple(l.split()[:2]): l.split()[2] for l in text(ROOT / "go.sum").splitlines() if l}
    module = text(ROOT / "go.mod")
    if re.search(r"^(?:replace|exclude)\b", module, re.M):
        raise ValueError("Check replacements or exclusions before updating the attribution inventory.")
    for name, version, indirect in re.findall(r"^\s+(\S+) (v\S+)( // indirect)?$", module, re.M):
        cache = re.sub(r"[A-Z]", lambda m: "!" + m[0].lower(), name + "@" + version)
        yield ("go", name, version, "indirect" if indirect else "direct",
               "https://pkg.go.dev/" + name + "@" + version,
               hashes[name, version], Path(paths["GOMODCACHE"]) / cache)

    config = json.loads((APP / ".dart_tool/package_config.json").read_bytes())
    folders = {p["name"]: pubpath(p["rootUri"]) for p in config["packages"]
               if p["rootUri"].startswith("file:")}
    sdk = pubpath(config["flutterRoot"])
    url = "https://github.com/flutter/flutter/tree/" + config["flutterVersion"]
    yield ("flutter-sdk", "Flutter", config["flutterVersion"], "toolchain", url, None, sdk)
    yield ("dart-sdk", "Dart", config["generatorVersion"], "toolchain", "https://dart.dev/",
           None, sdk / "bin/cache/dart-sdk")

    lock = text(APP / "pubspec.lock")
    for name, block in re.findall(r"^  ([a-z0-9_]+):\n((?:    .*\n)+)", lock, re.M):
        values = {a: b.strip('"') for a, b in re.findall(r"^ +(\w+): (.*)$", block, re.M)}
        folder = folders[name]
        if values["source"] == "sdk":
            yield ("flutter", name, config["flutterVersion"], values["dependency"], url, None, folder)
        else:
            version = values["version"]
            if (values["source"] != "hosted" or values["url"] != "https://pub.dev" or
                    folder.name != name + "-" + version):
                raise ValueError("Resolve and review the current lockfile for " + name)
            yield ("pub", name, version, values["dependency"],
                   f"https://pub.dev/packages/{name}/versions/{version}", values["sha256"], folder)


def notice_files(path):
    if not path.is_dir():
        return []
    return sorted((f for f in path.iterdir()
                   if f.is_file() and re.match(r"(?i)^(licen[sc]e|copying|patents|copyright|notice)([._-].*)?$", f.name)),
                  key=lambda f: f.name)


def classification(raw):
    # Search hints only. No inference about transitive licenses or compatibility.
    for phrase, label in (
        ("mozilla public license version 2.0", "MPL-2.0"),
        ("gnu lesser general public license", "LGPL family"),
        ("gnu general public license", "GPL family"),
        ("apache license", "Apache family"),
        ("this is free and unencumbered software", "Unlicense"),
        ("permission is hereby granted, free of charge", "MIT family"),
        ("redistribution and use in source and binary forms", "BSD family"),
        ("additional ip rights grant", "Additional patent terms"),
    ):
        if phrase in " ".join(raw.lower().split()):
            return label
    return "See text"


def asset_files():
    patterns = (
        "app/assets/**/*", "app/windows/*LICENSE*", "app/windows/runner/resources/*",
        "app/android/app/src/main/res/**/*", "backend/internal/atlas/*", "backend/internal/foods/*.gz",
        "backend/campaigns/*.json", "backend/contracts/**/*.lifeos-*", "backend/contracts/**/*.json", "backend/careers_data/*.json",
        "backend/tools/careers-data/*.parquet", "backend/tools/careers-data/manifest.json", "web/*",
        "backend/extension/daily/*", "backend/workers/diary/*LICENSE*",
    )
    for p in sorted({p for pattern in patterns for p in ROOT.glob(pattern) if p.is_file()}):
        if p.parent == APP / "assets" and p.suffix == ".go":
            continue  # Server-side Go source, outside Flutter's declared asset directories.
        if p == APP / "assets/legal/third-party-notices.txt":
            continue  # Public Android builds copy the generated text here.
        if p.is_symlink() or ROOT not in p.resolve().parents or p.name.startswith("."):
            raise ValueError("Review unexpected asset path.")
        yield p


def inventory():
    receipts, notices = [], {}
    for group, name, version, role, url, pin, folder in packages():
        record = dict(ecosystem=group, name=name, version=version, role=role,
                      source=url, upstreamChecksum=pin, notices=[])
        files = notice_files(folder)
        if group == "flutter" and not files:
            files = notice_files(folder.parent.parent)
        for f in files:
            raw = normalized(f)
            mark = digest(raw)
            body = raw.decode("utf-8-sig")
            label = "Flutter engine aggregate" if name == "sky_engine" else classification(body)
            record["notices"].append(dict(file=f.name, sha256=mark, textHint=label))
            notices.setdefault(mark, (body, []))[1].append(f"{group} {name} {version} ({f.name})")
        if not record["notices"]:
            raise ValueError("Missing local notices for " + name + ". Resolve the locked dependency first.")
        receipts.append(record)
    assets = [dict(path=p.relative_to(ROOT).as_posix(), sha256=digest(normalized(p))) for p in asset_files()]
    return dict(format=1, checksums="SHA-256, LF-normalized text, original binary bytes",
                scope="Declared packages and checked-in assets. See THIRD_PARTY.md for separate runtime dependencies.",
                packages=receipts, assets=assets), notices


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    records, notices = inventory()
    output = ["LifeOS | Third-party attribution texts", "",
              "Each listed component retains its own terms. See THIRD_PARTY.md for asset attribution",
              "and deployment/ci/legal/third-party-inventory.json for versions, scope, links and lockfile checksums.",
              "This list includes development tools and dependencies targeting other platforms.", "",
              text(ROOT / "THIRD_PARTY.md"), ""]
    for name in ("backend/internal/atlas/LICENSE", "app/assets/hobbies/flags-LICENSE.txt",
                 "app/windows/WireGuard-LICENSE.txt",
                 "backend/workers/diary/Whisper-LICENSE"):
        output.extend(["=" * 80, name, "", text(ROOT / name), ""])
    dataset = "backend/tools/careers-data/README.md"
    heading = "## Careers historical exercise data"
    _, marker, body = text(ROOT / dataset).partition("\n" + heading + "\n")
    if not marker or not body.strip():
        raise SystemExit("Missing historical exercise data attribution")
    output.extend(["=" * 80, dataset, "", heading + "\n" + body, ""])
    for mark, (body, titles) in notices.items():
        output.extend(["=" * 80, *titles, "SHA-256 " + mark, "", body, ""])
    for name, content in (
        ("third-party-inventory.json", json.dumps(records, ensure_ascii=False, indent=2) + "\n"),
        ("third-party-notices.txt", "\n".join(output)),
    ):
        path = LEGAL / name
        if args.check:
            if normalized(path) != content.encode():
                raise SystemExit(f"{name} differs from the resolved inventory")
        else:
            path.write_bytes(content.encode())
    print(f"{len(records['packages'])} package and SDK entries, {len(notices)} unique notices, "
          f"{len(records['assets'])} assets")


if __name__ == "__main__":
    main()
