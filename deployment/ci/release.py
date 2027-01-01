"""Assemble, authenticate and atomically stage a reviewed LifeOS release."""
import argparse
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import struct
import subprocess
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parents[2]
ABIS = ("arm64-v8a", "armeabi-v7a", "x86_64")
MIB = 1 << 20


def require(ok, why):
    if not ok:
        raise ValueError(why)


def release_id(tag, revision):
    match = re.fullmatch(r"v([1-9][0-9]{0,2})\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]?)(?:-beta\.([1-9][0-9]{0,2})|\+build\.[1-9][0-9]{0,2})?", tag)
    require(match and re.fullmatch("[a-f0-9]{40}", revision), "Use an exact protected release tag and commit.")
    major, minor, patch = map(int, match.groups()[:3])
    # Leave space for 998 beta builds before every stable version.
    code = ((major * 100 + minor) * 100 + patch) * 1000 + int(match[4] or 999)
    require(code <= 2100000000 and match[4] != "999", "Unsupported build number.")
    return dict(versionCode=code, versionName=f"{major}.{minor}.{patch}",
                channel="beta" if match[4] else "stable", sourceRevision=revision)


def check_sources(info):
    v = info["versionName"]
    require(re.search(r"^version: " + re.escape(v) + r"\+[0-9]+$", (ROOT / "app/pubspec.yaml").read_text(), re.M)
            and json.loads((ROOT / "backend/extension/daily/manifest.json").read_bytes())["version"] == v
            and json.loads((ROOT / "app/assets/updates/notes.json").read_bytes())["version"] == v
            and f"const _desktopVersion = '{v}';" in (ROOT / "app/lib/desktop_services.dart").read_text(encoding="utf-8"),
            "Align the release tag, extension, clients and release notes.")


def signing_key():
    # Read the same public verification key that ships in this client's updater.
    src = (ROOT / "app/lib/windows_blocks.dart").read_text(encoding="utf-8")
    return base64.urlsafe_b64decode(re.search(r"const windowsReleaseKey = '([A-Za-z0-9_=-]+)';", src)[1])


def sign(key, message):
    with tempfile.TemporaryDirectory() as folder:
        path = Path(folder) / "payload"
        path.write_bytes(message)
        return subprocess.run(["openssl", "pkeyutl", "-sign", "-rawin", "-keyform", "DER",
                               "-inkey", "/dev/stdin", "-in", str(path)], input=key, check=True,
                              stdout=subprocess.PIPE, stderr=subprocess.DEVNULL).stdout


def authenticate(message, signature):
    with tempfile.TemporaryDirectory() as folder:
        path = Path(folder)
        (path / "public.der").write_bytes(bytes.fromhex("302a300506032b6570032100") + signing_key())
        (path / "payload").write_bytes(message)
        (path / "signature").write_bytes(signature)
        subprocess.run(["openssl", "pkeyutl", "-verify", "-rawin", "-keyform", "DER", "-pubin",
                        "-inkey", "public.der", "-in", "payload", "-sigfile", "signature"],
                       cwd=path, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def checksum(path):
    digest = hashlib.sha256()
    require(path.is_file() and not path.is_symlink(), "Unexpected package type.")
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(MIB), b""):
            digest.update(chunk)
    return digest.hexdigest()


def binary(path, limit):
    require(0 < path.stat().st_size <= limit * MIB, f"Check size of {path.name}.")
    return dict(sha256=checksum(path), sizeBytes=path.stat().st_size)


def check_blocks(installer, encoded):
    require(len(encoded) <= 54 * 1024, "Oversized installer map.")
    raw = base64.b64decode(encoded, validate=True)
    require(raw and len(raw) % 36 == 0, "Truncated installer map.")
    with installer.open("rb") as f:
        for i in range(0, len(raw), 36):
            length = struct.unpack_from(">I", raw, i)[0]
            require(0 < length <= 2 * MIB and (length >= 640 * 1024 or i + 36 == len(raw)),
                    "Invalid installer block length.")
            block = f.read(length)
            require(len(block) == length and hashlib.sha256(block).digest() == raw[i + 4:i + 36],
                    "Installer block mismatch.")
        require(not f.read(1), "Incomplete installer map.")


def installer_name(info):
    return "LifeOS-" + info["versionName"] + "-Setup-x64.exe"


def names(info):
    return sorted(["app.apk", "windows.json", "release.json", installer_name(info),
                   "LifeOS-Browser.zip", "third-party-notices.txt", "third-party-inventory.json",
                   *(abi + ".apk" for abi in ABIS)])


def sums(folder, info):
    return "".join(f"{checksum(folder / name)}  {name}\n" for name in names(info)).encode()


def win_messages(w):
    full = "LifeOS-Setup-x64\n{versionName}\n{versionCode}\n{sha256}\n{sizeBytes}".format(**w)
    blocks = "LifeOS-Blocks-v1\n" + w["sha256"] + "\n" + hashlib.sha256(w["blocksV1"].encode()).hexdigest()
    return full.encode(), blocks.encode()


def assemble(folder, info, prepared):
    check_sources(info)
    key = base64.b64decode(os.environ.pop("WINDOWS_UPDATE_KEY_B64"), validate=True)
    for name in (installer_name(info), "LifeOS-Browser.zip"):
        shutil.copyfile(prepared / name, folder / name)
    for name in ("third-party-notices.txt", "third-party-inventory.json"):
        shutil.copyfile(Path(__file__).resolve().parent / "legal" / name, folder / name)
    installer = folder / installer_name(info)
    with zipfile.ZipFile(folder / "LifeOS-Browser.zip") as archive:
        require(sorted(archive.namelist()) == sorted(["manifest.json", "daily.js", "lifeos.png", "picker.js", "picker.html"])
                and json.loads(archive.read("manifest.json"))["version"] == info["versionName"]
                and ("/tree/" + info["sourceRevision"]).encode() in archive.read("picker.html")
                and archive.testzip() is None, "Companion archive or source mismatch.")
    blocks = (prepared / "blocks.txt").read_text(encoding="ascii")
    check_blocks(installer, blocks)
    notes = json.loads((ROOT / "app/assets/updates/notes.json").read_bytes())
    titles = " · ".join(h["title"] for h in notes["highlights"])
    windows = dict(info, **binary(installer, 700), blocksV1=blocks, releaseNotes=titles)
    for field, message in zip(("signature", "blocksSignature"), win_messages(windows)):
        windows[field] = base64.b64encode(sign(key, message)).decode()
    android = dict(info, **binary(folder / "app.apk", 200), url="/api/app.apk",
                   releaseNotes=titles, minSdk=30, minimumApi=1, maximumApi=1, architectures={})
    query = "&channel=beta" if info["channel"] == "beta" else ""
    for abi in ABIS:
        android["architectures"][abi] = dict(binary(folder / (abi + ".apk"), 200),
                                              url="/api/app.apk?abi=" + abi + query)
    for name, data in (("windows.json", windows), ("release.json", android)):
        raw = json.dumps(data, separators=(",", ":")).encode()
        require(len(raw) < 65536, f"Manifest too large: {name}")
        (folder / name).write_bytes(raw)
    digest = sums(folder, info)
    (folder / "SHA256SUMS").write_bytes(digest)
    (folder / "SHA256SUMS.sig").write_bytes(sign(key, digest))
    verify(folder, info)


def verify(folder, info):
    expected = names(info) + ["SHA256SUMS", "SHA256SUMS.sig"]
    require(sorted(p.name for p in folder.iterdir()) == sorted(expected)
            and all(not (folder / name).is_symlink() for name in expected), "Unexpected release contents.")
    checks = (folder / "SHA256SUMS").read_bytes()
    authenticate(checks, (folder / "SHA256SUMS.sig").read_bytes())
    require(checks == sums(folder, info), "Distribution checksums do not match.")
    for name in ("release.json", "windows.json"):
        manifest = json.loads((folder / name).read_bytes())
        require(all(manifest.get(k) == v for k, v in info.items()), "Release identity mismatch.")
    for field, message in zip(("signature", "blocksSignature"), win_messages(manifest)):
        authenticate(message, base64.b64decode(manifest[field], validate=True))


def stage(folder, info, state):
    """Install before server cutover. Stable stays invisible until the matching image starts."""
    import fcntl
    require(state.is_dir() and state.stat().st_uid == os.getuid() and not state.stat().st_mode & 0o077,
            "Choose a private LifeOS installation.")
    with (state / "lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        root = state / "releases"
        current = json.loads((state / "server.json").read_bytes())["revision"]
        require(re.fullmatch("[a-f0-9]{40}", current), "Invalid active revision.")
        revision, channel = info["sourceRevision"], info["channel"]
        active = root / "versions" / current / "stable"
        if not active.is_dir():
            active = root
        previous = [active]
        if channel == "beta":
            pointer = root / "beta.current"
            if pointer.exists():
                beta = pointer.read_text(encoding="ascii")
                require(re.fullmatch("[a-f0-9]{40}", beta), "Invalid beta pointer.")
                previous.append(root / "versions" / beta / "beta")
            else:
                previous.append(root / "beta")
        dest = root / "versions" / revision / channel
        for old in previous:
            for name in ("windows.json", "release.json"):
                if old != dest and (old / name).exists():
                    require(json.loads((old / name).read_bytes())["versionCode"] < info["versionCode"],
                            "Refusing a downgrade or reused release number.")
        dest.parent.mkdir(parents=True, exist_ok=True)
        for sub in (root / "versions", dest.parent):
            sub.chmod(0o755)
        if not dest.exists():
            with tempfile.TemporaryDirectory(dir=dest.parent) as temp:
                copy = Path(temp) / "new"
                copy.mkdir()
                for name in names(info) + ["SHA256SUMS", "SHA256SUMS.sig"]:
                    shutil.copyfile(folder / name, copy / name, follow_symlinks=False)
                    require((copy / name).is_file() and not (copy / name).is_symlink(), "Unsafe package.")
                    (copy / name).chmod(0o644)
                copy.chmod(0o755)
                verify(copy, info)
                copy.rename(dest)
        else:
            verify(dest, info)
            require((dest / "SHA256SUMS").read_bytes() == (folder / "SHA256SUMS").read_bytes(),
                    "A different build already occupies this revision.")
        if channel == "beta":
            with tempfile.NamedTemporaryFile(dir=root, delete=False) as tmp:
                tmp.write(revision.encode("ascii"))
            Path(tmp.name).chmod(0o644)
            os.replace(tmp.name, root / "beta.current")


def main():
    cli = argparse.ArgumentParser()
    cli.add_argument("action", choices=["identify", "assemble", "verify", "stage"])
    cli.add_argument("tag")
    cli.add_argument("revision")
    cli.add_argument("--state", type=Path, default=Path.home() / ".local/state/lifeos")
    cli.add_argument("--folder", type=Path, default=Path("dist"))
    cli.add_argument("--prepared", type=Path, default=Path("prepared"))
    args = cli.parse_args()
    info = release_id(args.tag, args.revision)
    if args.action == "identify":
        check_sources(info)
        print("BUILD=" + str(info["versionCode"]))
        print("VERSION=" + info["versionName"])
    elif args.action == "assemble":
        assemble(args.folder, info, args.prepared)
    elif args.action == "verify":
        verify(args.folder, info)
    else:
        stage(args.folder, info, args.state)


if __name__ == "__main__":
    main()
