"""Pack an Academy folder, upgrade a legacy archive or verify a .lifeos file.

python backend/tools/lifeos_package.py SOURCE OUTPUT.academy.lifeos
python backend/tools/lifeos_package.py --check OUTPUT.academy.lifeos
"""
import argparse
import hashlib
import json
from pathlib import Path
from zipfile import ZipFile, ZIP_STORED


def require(condition, message):
    if not condition:
        raise ValueError(message)


def load(source, verify):
    if source.is_dir():
        require(not verify, "Choose a .lifeos archive")
        files = {}
        for path in sorted(source.rglob("*")):
            require(not path.is_symlink() and path.resolve().is_relative_to(source.resolve()), "External path")
            if path.is_file():
                files[path.relative_to(source).as_posix()] = path.read_bytes()
    else:
        with ZipFile(source) as z:
            entries = z.infolist()
            require(entries and len(entries) == len(set(z.namelist())), "Empty or duplicate paths")
            require(sum(f.file_size for f in entries) <= 512 << 20, "Oversized content")
            if verify:
                first = entries[0]
                require(first.filename == "manifest.json" and first.compress_type == ZIP_STORED
                        and not first.flag_bits & 9 and not first.extra, "Invalid manifest header")
            files = {f.filename: z.read(f) for f in entries}
    for name in files:
        require("\\" not in name and ":" not in name and not set(name.split("/")) & {"", "..", "."}, "Unsafe path")
    manifest = json.loads(files.pop("manifest.json"))
    kind = {"lifeos.course/1": "course", "lifeos.research/1": "research"}[manifest["schema"]]
    envelope = dict(format="lifeos", format_version="2.0", destination=dict(app="academy", module=kind))
    if verify:
        require(all(manifest.get(k) == v for k, v in envelope.items()), "Incorrect envelope")
    else:
        manifest.update(envelope)
    if kind == "course":
        course = json.loads(files["course.json"])
        for key in ("package_id", "revision"):
            require(course[key] == manifest[key], "Course identity mismatch")
    else:
        for record in ("authors", "claims", "documents", "edges", "exhibits", "passages", "references", "terms"):
            lines = files["records/" + record + ".jsonl"].splitlines()
            require(len(lines) == manifest["counts"][record], "Count mismatch for " + record)
            for line in lines:
                require(isinstance(json.loads(line), dict), "Expected record object")
    inventory = [dict(path=k, bytes=len(v), sha256=hashlib.sha256(v).hexdigest()) for k, v in sorted(files.items())]
    if verify or source.is_file():
        require(sorted(manifest["files"], key=lambda x: x["path"]) == inventory, "Digest or inventory mismatch")
    manifest["files"] = inventory
    return manifest, files


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    parser.add_argument("source", type=Path)
    parser.add_argument("output", type=Path, nargs="?")
    args = parser.parse_args()
    m, files = load(args.source, args.check)
    raw = json.dumps(m, ensure_ascii=False, separators=(",", ":")).encode()
    require(len(raw) <= 512 << 10, "Manifest too large")
    if not args.check:
        require(args.output and args.output.name.endswith(".academy.lifeos"), "Use NAME.academy.lifeos")
        with ZipFile(args.output, "x", compression=ZIP_STORED) as z:
            z.writestr("manifest.json", raw)
            for name, data in files.items():
                z.writestr(name, data)
    print(m["destination"], m["package_id"], m["revision"], len(files), "files. Final content review occurs in LifeOS.")


if __name__ == "__main__":
    main()
