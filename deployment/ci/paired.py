"""Check a Windows candidate before switching Dokploy. Runs with publish.lock held."""
import base64
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tempfile

KEY = base64.urlsafe_b64decode("S1olxPOyCI3bgQ_aX62o4yryu88XpJXTRCWGz2pYRv8=")
PUBLIC = bytes.fromhex("302a300506032b6570032100") + KEY

def verify_signature(data, signature):
    with tempfile.TemporaryDirectory() as work:
        folder = Path(work)
        (folder/"pub").write_bytes(PUBLIC)
        (folder/"data").write_bytes(data.encode())
        (folder/"signature").write_bytes(base64.b64decode(signature,validate=True))
        subprocess.run(["openssl","pkeyutl","-verify","-pubin","-keyform","DER",
                        "-inkey","pub","-rawin","-in","data","-sigfile","signature"],
                       cwd=folder,check=True)

def prepare(revision):
    if not re.fullmatch("[a-f0-9]{40}",revision):
        raise ValueError("Invalid revision")
    dest = Path("releases")
    stage = Path("paired")/revision
    version = json.loads(Path("pending/release.json").read_text())["versionName"]
    if not re.fullmatch(r"\d{1,5}\.\d{1,2}\.\d{1,2}",version):
        raise ValueError("Invalid release version")
    current = json.loads((dest/"windows.json").read_text())
    if current.get("versionName")==version:
        return
    path = stage/"windows.json"
    if path.stat().st_size >= 65536:
        raise ValueError("Oversized Windows manifest")
    raw = path.read_bytes()
    m = json.loads(raw)
    name = "LifeOS-"+version+"-Setup-x64.exe"
    src = stage/name
    major,minor,patch = map(int,version.split("."))
    code = major*10000+minor*100+patch
    size = src.stat().st_size
    if (m["versionName"] != version or m["versionCode"] != code or
        code <= current["versionCode"] or m["sizeBytes"] != size):
        raise ValueError("Wrong Windows candidate")
    with src.open("rb") as f:
        digest = hashlib.file_digest(f,"sha256").hexdigest()
    if digest != m["sha256"]:
        raise ValueError("Corrupt Windows installer")
    verify_signature(f"LifeOS-Setup-x64\n{version}\n{code}\n{digest}\n{size}",m["signature"])
    blocks_hash = hashlib.sha256(m["blocksV1"].encode()).hexdigest()
    verify_signature(f"LifeOS-Blocks-v1\n{digest}\n{blocks_hash}",m["blocksSignature"])
    temp = dest/(name+".new")
    shutil.copyfile(src,temp)
    temp.chmod(0o644)
    os.replace(temp,dest/name)
    manifest = dest/"windows.json.new"
    manifest.write_bytes(raw)
    manifest.chmod(0o644)

if __name__=="__main__":
    prepare(sys.argv[1])
