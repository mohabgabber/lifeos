import unittest

from stage import scope, version


class StageTests(unittest.TestCase):
    def test_infrastructure_needs_no_client_release(self):
        self.assertEqual(scope(["deployment/deploy.yml", ".github/workflows/stage.yml", "README.md"],
                               "2.8.0", "2.8.0"), "")

    def test_hotfix_publishes_a_single_version(self):
        self.assertEqual(scope(["app/lib/main.dart"], "2.8.0", version("version: 2.8.1+1\n")), "v2.8.1")

    def test_rejects_downgrade_or_unversioned_app(self):
        for path in ("backend/main.go", "web/index.html", "app/lib/test.dart", "deployment/ci/legal/a.json", "go.sum"):
            with self.assertRaises(ValueError):
                scope([path], "2.8.0", "2.8.0")
        with self.assertRaises(ValueError):
            scope([], "2.8.0", "2.7.1")


if __name__ == "__main__":
    unittest.main()
