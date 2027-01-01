from io import BytesIO
import unittest
from unittest.mock import Mock
from source_review import ROOT, notices, source_link


class DistributionTests(unittest.TestCase):
    env = dict(GITHUB_REPOSITORY="example/lifeos", GITHUB_SHA="1" * 40, PUBLIC_SOURCE="true")

    def test_bundled_notices(self):
        notices(ROOT)

    def test_no_network_for_private_or_invalid_input(self):
        for change in (dict(PUBLIC_SOURCE="false"), dict(GITHUB_SHA="main"),
                       dict(GITHUB_REPOSITORY="owner/../repo"), dict(GITHUB_REPOSITORY="secret@example.org/name")):
            fetch = Mock()
            with self.assertRaises(ValueError):
                source_link(self.env | change, fetch)
            fetch.assert_not_called()

    def test_exact_revision_and_matching_anonymous_files(self):
        def fixture(url, timeout):
            body = BytesIO((ROOT / url.rsplit("/", 1)[1]).read_bytes())
            body.geturl = lambda: url
            return body
        self.assertEqual(source_link(self.env, fixture), "https://github.com/example/lifeos/tree/" + "1" * 40)
        def incorrect(url, timeout):
            body = BytesIO(b"Sign in")
            body.geturl = lambda: url
            return body
        with self.assertRaises(ValueError):
            source_link(self.env, incorrect)


if __name__ == "__main__":
    unittest.main()
