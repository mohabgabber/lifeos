"""Local packages and generated test keys only. No network requests or uploads."""
import base64
import hashlib
import importlib.util
import json
import os
import shutil
import struct
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch
import zipfile

import release


SHA = "a" * 40
TAG = "v2.8.0"


class VersionTests(unittest.TestCase):
    def test_beta_order_and_legacy_upgrade(self):
        ids = [release.release_id(tag, SHA) for tag in (
            "v2.7.1", TAG + "-beta.1", TAG + "-beta.998", TAG, "v2.8.1-beta.1",
        )]
        codes = [item["versionCode"] for item in ids]
        self.assertEqual(codes, sorted(set(codes)))
        self.assertGreater(codes[0], 20701)
        self.assertEqual([item["channel"] for item in ids], ["stable", "beta", "beta", "stable", "beta"])
        self.assertEqual(ids[2]["versionName"], "2.8.0")

    def test_unpublished_build_retry_has_the_same_stable_identity(self):
        self.assertEqual(release.release_id(TAG + "+build.2", SHA), release.release_id(TAG, SHA))
        for suffix in ("+build.0", "+build.02", "-beta.1+build.2", "+build.2/test"):
            with self.assertRaises(ValueError):
                release.release_id(TAG + suffix, SHA)

    def test_reject_ambiguous_inputs(self):
        for tag in ("v2.08.0", TAG + "-beta.0", TAG + "-beta.999", TAG + "/test",
                    TAG + "\n", "v2.100.0", "v999.99.99"):
            with self.assertRaises(ValueError):
                release.release_id(tag, SHA)
        with self.assertRaises(ValueError):
            release.release_id(TAG, "../" + SHA)

    def test_installer_index_covers_every_byte(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "installer"
            path.write_bytes(b"test")
            encoded = base64.b64encode(struct.pack(">I", 4) + hashlib.sha256(b"test").digest()).decode()
            release.check_blocks(path, encoded)
            for damaged in (b"tes", b"test!", b"TEST"):
                path.write_bytes(damaged)
                with self.assertRaises(ValueError):
                    release.check_blocks(path, encoded)


class DispatchTests(unittest.TestCase):
    def test_synthetic_dispatch_is_private_even_on_failure(self):
        target = release.ROOT / "deployment" / "dispatch.py"
        spec = importlib.util.spec_from_file_location("lifeos_dispatch", target)
        deployment = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(deployment)
        with tempfile.TemporaryDirectory() as tmp:
            deployment.__file__ = str(Path(tmp) / "deployment/dispatch.py")
            (Path(tmp) / "dist").mkdir()
            fixture = {
                "DEPLOY_SSH_KEY": "-----BEGIN OPENSSH PRIVATE KEY-----\nAA==\n-----END OPENSSH PRIVATE KEY-----",
                "DEPLOY_HOST": "sample.example.org", "DEPLOY_USER": "fixture",
                "DEPLOY_HOST_KEY": "ssh-ed25519 " + "A" * 68,
                "RELEASE_REVISION": SHA, "RELEASE_IMAGE": "ghcr.io/example/lifeos@sha256:" + "b" * 64,
                "RELEASE_TAG": TAG,
            }
            folders = []

            def simulate(argv, *, cwd, env, stdout, stderr, **kwargs):
                folders.append(cwd)
                self.assertEqual(stdout, subprocess.DEVNULL)
                self.assertEqual(stderr, subprocess.DEVNULL)
                self.assertNotIn(fixture["DEPLOY_HOST"], str(argv))
                self.assertNotIn("DEPLOY_SSH_KEY", env)
                self.assertIn("StrictHostKeyChecking=yes", " ".join(argv))
                self.assertIn("HostKeyAlias=lifeos-target", " ".join(argv))
                self.assertEqual((cwd / "hosts").read_text().strip(), "lifeos-target " + fixture["DEPLOY_HOST_KEY"])
                inventory = json.loads((cwd / "inventory.yml").read_text())
                node = inventory["all"]["children"]["production"]["hosts"]["lifeos"]
                self.assertEqual(node["release_tag"], TAG)
                self.assertEqual(node["ansible_host"], fixture["DEPLOY_HOST"])
                if len(folders) == 2:
                    raise subprocess.CalledProcessError(1, "mock")

            for fail in (False, True):
                with patch.dict(os.environ, fixture), patch.object(subprocess, "run", simulate), patch.object(os, "umask"):
                    if fail:
                        with self.assertRaises(subprocess.CalledProcessError):
                            deployment.dispatch()
                    else:
                        deployment.dispatch()
                self.assertFalse(folders[-1].exists())


@unittest.skipUnless(sys.platform.startswith("linux") and shutil.which("openssl"), "Linux signing runner")
class DistributionTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        root = Path(tmp.name)
        self.state = root / "state"
        self.state.mkdir(mode=0o700)
        self.releases = self.state / "releases"
        self.releases.mkdir()
        (self.state / "server.json").write_text(json.dumps(dict(revision="f" * 40)))
        self.prepared = root / "prepared"
        self.folder = root / "dist"
        self.prepared.mkdir()
        self.folder.mkdir()
        self.key = subprocess.check_output(["openssl", "genpkey", "-algorithm", "ED25519", "-outform", "DER"])
        pub = subprocess.check_output(["openssl", "pkey", "-inform", "DER", "-pubout", "-outform", "DER"],
                                      input=self.key)
        key = patch.object(release, "signing_key", return_value=pub[-32:])
        key.start()
        self.addCleanup(key.stop)
        self.info = release.release_id(TAG, SHA)
        version = self.info["versionName"]
        (self.prepared / release.installer_name(self.info)).write_bytes(b"test")
        block = struct.pack(">I", 4) + hashlib.sha256(b"test").digest()
        (self.prepared / "blocks.txt").write_bytes(base64.b64encode(block))
        with zipfile.ZipFile(self.prepared / "LifeOS-Browser.zip", "w") as companion:
            companion.writestr("manifest.json", json.dumps(dict(version=version)))
            companion.writestr("picker.html", "/tree/" + SHA)
            for f in ("lifeos.png", "picker.js", "daily.js"):
                companion.writestr(f, "sample")
        for apk in ["app", *release.ABIS]:
            (self.folder / (apk + ".apk")).write_bytes(apk.encode())

    def make(self):
        # Source version changes independently from this synthetic fixture.
        with patch.object(release, "check_sources"), patch.dict(os.environ, WINDOWS_UPDATE_KEY_B64=base64.b64encode(self.key).decode()):
            release.assemble(self.folder, self.info, self.prepared)

    def test_stable_is_immutable_and_idempotent(self):
        self.make()
        for _ in range(2):
            release.stage(self.folder, self.info, self.state)
        active = self.releases / "versions" / SHA / "stable"
        release.verify(active, self.info)
        self.assertFalse((self.releases / "beta.current").exists())
        (self.folder / "app.apk").write_bytes(b"replacement")
        self.make()
        with self.assertRaises(ValueError):
            release.stage(self.folder, self.info, self.state)
        self.assertEqual((active / "app.apk").read_bytes(), b"app")

    def test_beta_stages_only_after_signature_and_identity_verify(self):
        self.info = release.release_id(TAG + "-beta.1", SHA)
        self.make()
        pointer = self.releases / "beta.current"
        (self.folder / "app.apk").write_bytes(b"tamper")
        with self.assertRaises(ValueError):
            release.stage(self.folder, self.info, self.state)
        self.assertFalse(pointer.exists())
        (self.folder / "app.apk").write_bytes(b"app")
        with self.assertRaises(ValueError):
            release.stage(self.folder, dict(self.info, sourceRevision="b" * 40), self.state)
        self.assertFalse(pointer.exists())
        release.stage(self.folder, self.info, self.state)
        self.assertEqual(pointer.read_bytes(), SHA.encode())
        self.assertFalse((self.releases / "versions" / SHA / "stable").exists())

    def test_rejects_extra_files_and_downgrades(self):
        self.make()
        extra = self.folder / "private-config"
        extra.write_bytes(b"fixture")
        with self.assertRaises(ValueError):
            release.verify(self.folder, self.info)
        extra.unlink()
        (self.releases / "windows.json").write_text(json.dumps(dict(versionCode=99999999)))
        with self.assertRaises(ValueError):
            release.stage(self.folder, self.info, self.state)
        self.assertFalse((self.releases / "versions").exists())


if __name__ == "__main__":
    unittest.main()
