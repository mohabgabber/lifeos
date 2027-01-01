"""No credentials, running containers or network are required."""
import json
import shutil
import subprocess
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import lifeos


def sample():
    rev = "e" * 40
    return dict(format=1, url="https://home.example.org", database="ledger",
                revision=rev, image="lifeos-local:" + rev, port=8080,
                addons=[], options={}, timezone="UTC",
                keys={k: "a" * 64 for k in lifeos.KEYS})


class DeploymentTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.state = Path(temp.name)
        self.config = sample()
        self.stack = lifeos.Stack(self.state, self.config)

    def test_bad_options_fail_closed(self):
        for field, value in (("url", "http://example.org"), ("url", "https://user@example.org"),
                             ("url", "https://example.org/path"), ("database", "db;"),
                             ("image", "registry/app:latest"), ("port", 70000),
                             ("options", {"COMPOSE_FILE": "other"}),
                             ("options", {"LIFEOS_SOURCE_REPOSITORY": "https://foo@example.org/owner/lifeos"}),
                             ("options", {"LIFEOS_SOURCE_REPOSITORY": "https://example.org/owner/app.git"}),
                             ("options", {"LIFEOS_SOURCE_REPOSITORY": "https://example.org/owner/app/tree/main"}),
                             ("options", {"LIFEOS_OFFICIAL_ORIGIN": "https://other.example.org"}),
                             ("addons", ["gateway"]), ("keys", {})):
            with self.subTest(field=field), self.assertRaises(lifeos.Problem):
                lifeos.validated(dict(self.config, **{field: value}))

    def test_keys_stable_across_install_retry(self):
        cli = lifeos.parser().parse_args(["install", "--url", self.config["url"], "--image",
                                         "ghcr.io/example/lifeos@sha256:" + "c"*64,
                                         "--revision", self.config["revision"]])
        with patch.object(lifeos, "inspect_host"), patch.object(lifeos, "execute", return_value=""), \
                patch.object(lifeos.Stack, "prepare", side_effect=lifeos.Problem("offline")):
            for _ in range(2):
                with self.assertRaises(lifeos.Problem):
                    lifeos.dispatch(cli, self.state)
                keys = json.loads((self.state/"bootstrap.json").read_text())["config"]["keys"]
                self.assertEqual(len(set(keys.values())), len(keys))
                if not _:
                    original = keys
                else:
                    self.assertEqual(keys, original)

    def test_clean_checkout_and_private_location(self):
        with patch.object(lifeos, "execute", side_effect=[self.config["revision"], " M backend/main.go"]):
            with self.assertRaisesRegex(lifeos.Problem, "clean checkout"):
                lifeos.check_checkout(self.config)
        with patch.object(lifeos, "execute", side_effect=[self.config["revision"], ""]):
            lifeos.check_checkout(self.config)
        with self.assertRaisesRegex(lifeos.Problem, "outside the checkout"):
            self.stack.backup(lifeos.ROOT / "private-copy")

    def test_restore_interruption_preserves_staged_database(self):
        source = self.state / "backup"
        source.mkdir()
        lifeos.atomic(source / "server.json", self.config)
        (source / "database.dump").write_bytes(b"PGDMPfixture")
        lifeos.atomic(source / "checksums.json", {p.name: lifeos.checksum(p) for p in source.iterdir()})
        self.assertIsNone(lifeos.parser().parse_args(["restore", str(source)]).port)
        cli = lifeos.parser().parse_args(["restore", str(source), "--port", "19082"])
        with patch.object(lifeos, "execute", return_value=""), patch.object(lifeos, "inspect_host"), \
                patch.object(lifeos.Stack, "prepare"), patch.object(lifeos.Stack, "start_database"), \
                patch.object(lifeos.Stack, "restore_database") as restore, \
                patch.object(lifeos.Stack, "migrate", side_effect=[lifeos.Problem("interrupt"), None]), \
                patch.object(lifeos.Stack, "activate"):
            with self.assertRaisesRegex(lifeos.Problem, "interrupt"):
                lifeos.dispatch(cli, self.state)
            pending = json.loads((self.state / "bootstrap.json").read_text())
            self.assertTrue(pending["staged"])
            lifeos.dispatch(cli, self.state)
            restore.assert_called_once()
            self.assertEqual(json.loads((self.state / "server.json").read_text())["port"], 19082)
            self.assertEqual(lifeos.verify(source)["port"],8080)
            self.assertEqual(json.loads((self.state / "server.json").read_text()), pending["config"])

    def test_protected_backup_tamper_detection(self):
        dest = self.state/"backup"
        def fake_dump(*args, stdout, **opts):
            stdout.write(b"PGDMP-test")
        with patch.object(self.stack, "sql", return_value="5"), patch.object(self.stack, "db", fake_dump):
            self.stack.backup(dest)
        self.assertEqual(lifeos.verify(dest), self.config)
        (dest/"database.dump").write_bytes(b"PGDMP-other")
        with self.assertRaises(lifeos.Problem):
            lifeos.verify(dest)

    def test_update_survives_failure(self):
        target = lifeos.Stack(self.state, dict(self.config, database=lifeos.candidate_database()))
        with patch.object(self.stack, "dc"), patch.object(self.stack, "sql", return_value="7"), \
                patch.object(self.stack, "db", return_value="/db 9999999999 0 9999999999 0% /db"), \
                patch.object(self.stack, "backup"), patch.object(target, "restore_database"), \
                patch.object(target, "migrate") as migration, patch.object(self.stack, "activate") as prior, \
                patch.object(target, "activate", side_effect=lifeos.Problem("unhealthy")):
            with self.assertRaises(lifeos.Problem):
                lifeos.cutover(self.stack, target)
        migration.assert_called_once()
        prior.assert_called_once()
        self.assertEqual(json.loads((self.state / "server.json").read_text()), self.config)
        self.assertFalse((self.state / "switch.json").exists())

    def test_no_error_detail_leak(self):
        failure = subprocess.CalledProcessError(1, "opaque", stderr=b"private")
        with patch.object(subprocess, "run", side_effect=failure), self.assertRaises(lifeos.Problem) as err:
            lifeos.execute(["echo", "opaque"])
        self.assertNotIn("private", str(err.exception))
        self.assertNotIn("opaque", str(err.exception))

    @unittest.skipUnless(shutil.which("docker"), "Docker CLI not installed")
    def test_gateway_build_paths(self):
        # The standalone gateway is the first Compose file, so its directory
        # anchors the build contexts for both services.
        result = subprocess.run(
            ["docker", "compose", "-p", "lifeos-shield", "-f", "deployment/compose/shield.yaml",
             "-f", "deployment/shield/tor.yaml", "config", "--format", "json"],
            cwd=lifeos.ROOT, capture_output=True, text=True, check=True,
            env={**self.stack.env, "SHIELD_HOST": "gateway.example.org", "SHIELD_IMAGE_TAG": "test"})
        services = json.loads(result.stdout)["services"]
        for service, filename in (("shield", "Dockerfile"), ("shield-tor", "Tor.Dockerfile")):
            build = services[service]["build"]
            dockerfile = Path(build["context"]) / build["dockerfile"]
            self.assertEqual(dockerfile.resolve(), lifeos.ROOT / "deployment/shield" / filename)
            self.assertTrue(dockerfile.is_file())

    @unittest.skipUnless(shutil.which("docker"), "Docker CLI not installed")
    def test_compose_render(self):
        for profile in ("core", "full"):
            c = sample()
            c["addons"] = lifeos.profiles(profile, [], [])
            if profile == "full":
                c["options"]["LIFEOS_SOURCE_REPOSITORY"] = "https://github.com/OWNER/lifeos"
            stack = lifeos.Stack(self.state, c)
            render = subprocess.run(stack.cmd + ["config", "--format", "json"], env=stack.env,
                                    capture_output=True, text=True, cwd=lifeos.ROOT)
            self.assertEqual(render.returncode, 0, render.stderr)
            services = json.loads(render.stdout)["services"]
            app = services["app"]
            self.assertEqual(app["ports"][0]["host_ip"], "127.0.0.1")
            self.assertEqual(app["environment"]["LIFEOS_TIMEZONE"], "UTC")
            self.assertEqual(app["environment"]["LIFEOS_OFFICIAL_ORIGIN"], "")
            self.assertEqual(app["environment"]["LIFEOS_SOURCE_REPOSITORY"],
                             c["options"].get("LIFEOS_SOURCE_REPOSITORY", ""))
            if profile == "core":
                self.assertEqual(set(services), {"app", "db"})
            else:
                self.assertEqual(set(services), {"app", "db", "narration", "encoder", "diary-stt", "audio-encoder"})
                workers = {"encoder": "cinema", "audio-encoder": "cinema",
                           "diary-stt": "diary", "narration": "narration"}
                for service, directory in workers.items():
                    context = Path(services[service]["build"]["context"]).resolve()
                    self.assertEqual(context, lifeos.ROOT / "backend/workers" / directory)
                    self.assertTrue((context / "Dockerfile").is_file())
                for name, service in services.items():
                    if name == "app":
                        continue
                    self.assertFalse(service.get("ports"))
                    self.assertTrue(service["networks"].keys() & app["networks"].keys())
                    self.assertNotIn("DATABASE_URL", service.get("environment", {}))


if __name__ == "__main__":
    unittest.main()
