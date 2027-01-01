"""Transport Docker save archives without resending content-addressed blobs.
No archive path is ever extracted to the host. Only SHA-256 keys are cached.
"""
import hashlib
import os
from pathlib import Path
import re
import shutil
import sys
import tarfile
import tempfile

BLOB = re.compile(r"blobs/sha256/([0-9a-f]{64})")
REF = re.compile(r"lifeos-ref/([0-9a-f]{64})")
MIN = 1024 * 1024

def transfer(src, dst, cache=None, known=()):
    saved = 0
    size = 0
    with tarfile.open(fileobj=src,mode="r|",bufsize=1<<20) as source, \
         tarfile.open(fileobj=dst,mode="w|",bufsize=1<<20) as target:
        for item in source:
            key = BLOB.fullmatch(item.name)
            ref = REF.fullmatch(item.name)
            if item.isdir():
                target.addfile(item)
                continue
            if not item.isfile() or item.size < 0:
                raise ValueError("Unexpected Docker archive entry")
            if ref:
                if cache is None or item.size:
                    raise ValueError("Invalid layer reference")
                blob = cache/ref[1]
                with blob.open("rb") as f:
                    if hashlib.file_digest(f, "sha256").hexdigest() != ref[1]:
                        raise ValueError("Damaged cached layer")
                    f.seek(0)
                    item.name = "blobs/sha256/"+ref[1]
                    item.size = blob.stat().st_size
                    size += item.size
                    if size > 3<<30:
                        raise ValueError("Image exceeds transfer limit")
                    target.addfile(item, f)
                os.utime(blob, None)
                continue
            size += item.size
            if size > 3<<30:
                raise ValueError("Image exceeds transfer limit")
            f = source.extractfile(item)
            if key and item.size >= MIN:
                if cache is None and key[1] in known:
                    saved += item.size
                    item.name = "lifeos-ref/"+key[1]
                    item.size = 0
                    item.pax_headers = {}
                    target.addfile(item)
                    continue
                if cache is not None:
                    with tempfile.NamedTemporaryFile(dir=cache,delete=False) as tmp:
                        try:
                            shutil.copyfileobj(f,tmp,1<<20)
                            tmp.close()
                            with open(tmp.name,"rb") as local:
                                valid = hashlib.file_digest(local,"sha256").hexdigest() == key[1]
                                local.seek(0)
                                target.addfile(item, local)
                            if valid:
                                os.replace(tmp.name,cache/key[1])
                        finally:
                            Path(tmp.name).unlink(missing_ok=True)
                    continue
            target.addfile(item, f)
    return saved

def prune(cache):
    used = 0
    files = [f for f in cache.iterdir() if re.fullmatch("[a-f0-9]{64}", f.name)]
    for blob in sorted(files,key=lambda f:f.stat().st_mtime,reverse=True):
        used += blob.stat().st_size
        if used > 2<<30:
            blob.unlink()

if __name__ == "__main__":
    if sys.argv[1] == "pack":
        known = set(Path(sys.argv[2]).read_text().splitlines())
        saved = transfer(sys.stdin.buffer,sys.stdout.buffer,known=known)
        print(f"Reused {saved//1048576} MiB of image layers",file=sys.stderr)
    elif sys.argv[1] == "load":
        cache = Path(sys.argv[2])
        cache.mkdir(exist_ok=True,mode=0o700)
        transfer(sys.stdin.buffer,sys.stdout.buffer,cache)
        prune(cache)
    else:
        raise SystemExit(2)
