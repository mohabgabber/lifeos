"""Read-only collection of native release evidence. Run once per clean build lane."""
import argparse
from hashlib import sha256
import io
import json
import os
from pathlib import Path
import re
import xml.etree.ElementTree as ET
from zipfile import ZipFile

NOTICE = re.compile(r"(?i)(?:^|[/_.-])(?:licen[cs]es?|notices?|copying|copyright)(?:[._-]|$)")
FLAGS = re.compile(rb"(?:--(?:enable|disable)-(?:[a-z0-9-]+)|gpl=(?:true|false)|L?GPL version [0-9] or later)")
CACHE = Path(os.environ.get("GRADLE_USER_HOME", Path.home() / ".gradle")) / "caches/modules-2/files-2.1"


def digest(path):
    with path.open("rb") as stream:
        return sha256_stream(stream)


def sha256_stream(stream):
    result = sha256()
    while chunk := stream.read(1024 * 1024):
        result.update(chunk)
    return result.hexdigest()


def fields(raw):
    """Read length-delimited fields of AGP metadata_library_dependencies_report."""
    src = io.BytesIO(raw)

    def number():
        result = 0
        for shift in range(0, 70, 7):
            byte = src.read(1)
            if not byte:
                raise ValueError("Truncated Gradle metadata")
            result |= (byte[0] & 127) << shift
            if byte[0] < 128:
                return result
        raise ValueError("Invalid Gradle varint")

    while src.tell() < len(raw):
        key = number()
        wire = key & 7
        if wire == 0:
            number()
            continue
        length = number() if wire == 2 else {1: 8, 5: 4}.get(wire)
        if length is None or length > len(raw) - src.tell():
            raise ValueError("Unsupported Gradle metadata format")
        value = src.read(length)
        if wire == 2:
            yield key >> 3, value


class Collector:
    def __init__(self):
        self.records = []
        self.texts = {}
        self.gaps = []

    def notice(self, label, raw):
        key = sha256(raw).hexdigest()
        try:
            body = raw.decode("utf-8-sig")
        except UnicodeError:
            self.gaps.append("Inspect non-UTF8 notice in " + label)
            return
        self.texts.setdefault(key, (body, []))[1].append(label)

    def archive(self, data, source, apk=False):
        with ZipFile(data) as z:
            for item in sorted(z.infolist(), key=lambda item: item.filename):
                name = item.filename
                label = source + "/" + name
                if item.is_dir():
                    continue
                if not apk and source.endswith(".aar") and (name == "classes.jar" or name.startswith("libs/") and name.endswith(".jar")):
                    if item.file_size <= 64 * 1024 ** 2:
                        self.archive(io.BytesIO(z.read(item)), label)
                    else:
                        self.gaps.append("Large embedded JAR requires review in " + label)
                if name.endswith((".so", ".dex", ".version", "NOTICES.Z")) or NOTICE.search(name):
                    with z.open(item) as stream:
                        checksum = sha256_stream(stream)
                    row = dict(file=label, sha256=checksum)
                    if name.endswith(".version") and item.file_size < 120:
                        row["version"] = z.read(item).decode(errors="replace").strip()
                    if NOTICE.search(name) and not name.endswith("NOTICES.Z"):
                        if item.file_size <= 8 * 1024 ** 2:
                            self.notice(label, z.read(item))
                        else:
                            self.gaps.append("Oversized notice in " + label)
                    self.records.append(row)

    def android(self, apk, metadata):
        self.records.append(dict(file=apk.name, sha256=digest(apk), metadataSHA256=digest(metadata)))
        self.archive(apk, apk.name, apk=True)
        count = 0
        for key, entry in fields(metadata.read_bytes()):
            if key != 1:
                continue
            record = dict(fields(entry))
            module = dict(fields(record[1]))
            parts = [module[n].decode() for n in (1, 2, 5)]
            if any(not re.fullmatch(r"[\w.+-]+", p) or p in (".", "..") for p in parts):
                raise ValueError("Unexpected Maven coordinate")
            name = ":".join(parts)
            path = CACHE.joinpath(*parts)
            # AGP also lists dependency platforms and metadata-only modules.
            # Keep them visible for review without inventing a binary match.
            pin = dict(fields(record[2]))[1].hex() if 2 in record else None
            if pin is not None and len(pin) != 64:
                raise ValueError("Expected SHA-256 for " + name)
            count += 1
            row = dict(maven=name, sha256=pin, pomLicenses=[], matched=False)
            self.records.append(row)
            for f in sorted(path.glob("*/*")):
                if f.suffix == ".pom":
                    root = ET.parse(f).getroot()
                    for node in root.findall("./{*}licenses/{*}license"):
                        row["pomLicenses"].append(dict(
                            name=node.findtext("{*}name"), url=node.findtext("{*}url")))
                if pin and f.suffix in (".aar", ".jar") and digest(f) == pin:
                    row["matched"] = True
                    self.archive(f, name + "/" + f.name)
            if pin is None:
                self.gaps.append("No artifact hash in AGP report for " + name)
            elif not row["matched"]:
                self.gaps.append("No exact AAR/JAR in local cache for " + name)
            if not row["pomLicenses"]:
                self.gaps.append("Missing or inherited POM terms for " + name)
        if not count:
            raise ValueError("No dependencies in AGP release metadata")

    def windows(self, folder, extras, nuget):
        if not (folder / "LifeOS.exe").is_file():
            raise ValueError("Expected a staged Windows release folder")
        files = [(f, f.relative_to(folder).as_posix()) for f in sorted(folder.rglob("*"))
                 if f.is_file() and (f.suffix.lower() in (".dll", ".exe", ".msi") or NOTICE.search(f.name))]
        files.extend((f, f.name) for f in extras)
        for directory in nuget:
            for package in sorted(directory.iterdir()):
                if not package.is_dir():
                    continue
                notices = [f for f in sorted(package.iterdir()) if f.is_file() and NOTICE.search(f.name)]
                files.extend((f, "nuget/" + package.name + "/" + f.name) for f in notices)
                if not notices:
                    self.gaps.append("Review NuGet package " + package.name)
        for f, name in files:
            row = dict(file=name, sha256=digest(f))
            if f.name.lower() == "libmpv-2.dll":
                row["embeddedBuildHints"] = sorted({v.decode() for v in FLAGS.findall(f.read_bytes())})
            if NOTICE.search(f.name) and not name.endswith("NOTICES.Z"):
                self.notice(name, f.read_bytes())
            self.records.append(row)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True, help="New private directory")
    parser.add_argument("--revision", required=True, help="Full build commit")
    lane = parser.add_mutually_exclusive_group(required=True)
    lane.add_argument("--windows", type=Path)
    lane.add_argument("--apk", type=Path)
    parser.add_argument("--extra", action="append", type=Path, default=[])
    parser.add_argument("--metadata", type=Path)
    parser.add_argument("--nuget", action="append", type=Path, default=[])
    args = parser.parse_args()
    if not re.fullmatch("[0-9a-f]{40}", args.revision):
        parser.error("Provide the exact source revision")
    c = Collector()
    if args.apk:
        if not args.metadata or args.extra or args.nuget:
            parser.error("Supply --metadata from this APK's release build")
        c.android(args.apk, args.metadata)
    else:
        c.windows(args.windows, args.extra, args.nuget)
    args.output.mkdir(mode=0o700, parents=True, exist_ok=False)
    report = dict(buildRevision=args.revision, status="manual review required",
                  evidence=c.records, unresolved=c.gaps)
    (args.output / "inventory.json").write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf8")
    with (args.output / "notices.txt").open("w", encoding="utf8", newline="\n") as file:
        for mark, (body, labels) in sorted(c.texts.items()):
            file.write("\n".join(["=" * 72, *labels, mark, "", body, "", ""]))
    print(f"{len(c.records)} records, {len(c.texts)} distinct notices, {len(c.gaps)} metadata gaps. Review required.")


if __name__ == "__main__":
    main()
