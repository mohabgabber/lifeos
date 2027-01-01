#!/usr/bin/env python3
"""Generate temporary files only for the protected deployment job."""
import json
import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path


def required(key, pattern):
    value = os.environ.pop(key, "").strip()
    if not re.fullmatch(pattern, value):
        raise ValueError(key)
    return value


def dispatch():
    image = required("RELEASE_IMAGE", r"ghcr\.io/[a-z0-9._/-]+@sha256:[0-9a-f]{64}")
    revision = required("RELEASE_REVISION", "[a-f0-9]{40}")
    tag = required("RELEASE_TAG", r"v[0-9]+\.[0-9]+\.[0-9]+(-beta\.[0-9]+|\+build\.[1-9][0-9]{0,2})?")
    assets = Path(__file__).resolve().parents[1] / "dist"
    if not assets.is_dir() or assets.is_symlink():
        raise ValueError("Missing distribution directory")
    host = required("DEPLOY_HOST", r"[a-zA-Z0-9][a-zA-Z0-9.-]{0,252}")
    user = required("DEPLOY_USER", r"[a-z_][a-z0-9_-]{0,31}")
    pin = required("DEPLOY_HOST_KEY", r"ssh-ed25519 [a-zA-Z0-9+/]{60,128}={0,2}")
    key = required("DEPLOY_SSH_KEY", r"-----BEGIN OPENSSH PRIVATE KEY-----[\r\nA-Za-z0-9+/=]+-----END OPENSSH PRIVATE KEY-----")
    os.umask(0o077)
    with tempfile.TemporaryDirectory() as folder:
        work = Path(folder)
        (work / "key").write_text(key.replace("\r", "") + "\n")
        (work / "hosts").write_text("lifeos-target " + pin + "\n")
        # JSON is valid YAML. Only this fixed alias can be printed by the playbook.
        inventory = {"all": {"children": {"production": {"hosts": {"lifeos": {
            "ansible_host": host, "ansible_user": user, "release_image": image,
            "release_revision": revision, "release_tag": tag, "release_assets": str(assets),
            "ansible_python_interpreter": "/usr/bin/python3"
        }}}}}}
        (work / "inventory.yml").write_text(json.dumps(inventory))
        args = (f"-F /dev/null -o UserKnownHostsFile={work}/hosts -o GlobalKnownHostsFile=/dev/null "
                "-o HostKeyAlias=lifeos-target -o StrictHostKeyChecking=yes -o IdentitiesOnly=yes "
                "-o BatchMode=yes -o ForwardAgent=no -o ConnectTimeout=15")
        # No untrusted config, inherited release secrets or connection details in CI logs.
        subprocess.run(["ansible-playbook", "-i", str(work / "inventory.yml"), "--private-key",
                        str(work / "key"), "--ssh-common-args", args,
                        str(Path(__file__).resolve().with_name("deploy.yml"))],
                       check=True, cwd=work, env={"PATH": os.environ["PATH"], "HOME": folder,
                                                "LANG": "C.UTF-8", "ANSIBLE_HOST_KEY_CHECKING": "True"},
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, timeout=7200)


if __name__ == "__main__":
    try:
        dispatch()
    except (OSError, ValueError, subprocess.SubprocessError):
        sys.exit("Deployment did not verify. Inspect the release settings and run status privately on the host.")
    print("Deployment verified.")
