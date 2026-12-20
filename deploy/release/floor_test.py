"""Tests for floor.sh, which tag.sh and release.yml run before a release:
python3 -I -m unittest discover -s deploy/release -p '*_test.py'"""

import pathlib
import subprocess
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
FLOOR = ROOT / "deploy/release/floor.sh"
FILE = ROOT / "server/internal/workers/testdata/worker-floor.txt"


def floor(tag, given="3.3.0\n"):
    """floor.sh's exit status and errors for tag, with the floor given on
    stdin."""
    run = subprocess.run(["sh", str(FLOOR), tag, "-"], input=given, capture_output=True, text=True)
    return run.returncode, run.stderr


class FloorTest(unittest.TestCase):
    def test_releases_at_the_floor_or_later_pass(self):
        for tag in ["v3.3.0", "v3.3.0-rc.1", "v3.3.0-beta.2", "v3.3.1", "v3.4.0", "v3.10.0", "v4.0.0", "v10.0.0"]:
            with self.subTest(tag=tag):
                self.assertEqual((0, ""), floor(tag))

    def test_releases_before_the_floor_fail(self):
        for tag in ["v3.2.3", "v3.2.99", "v3.2.3-rc.1", "v2.9.9", "v0.5.9"]:
            with self.subTest(tag=tag):
                status, err = floor(tag)
                self.assertEqual(1, status)
                self.assertIn("before the workers' floor, 3.3.0", err)

    def test_a_floor_that_is_not_one_version_fails(self):
        for given in ["", "3.3\n", "3.3.0-rc.1\n", "v3.3.0\n", "3.3.0\n3.4.0\n", "three\n", "03.3.0\n", "3.03.0\n", "3.3.00\n"]:
            with self.subTest(given=given):
                status, err = floor("v3.4.0", given)
                self.assertEqual(1, status)
                self.assertIn("not one release version", err)

    def test_a_tag_that_is_not_a_version_fails(self):
        self.assertEqual(1, floor("v3.4")[0])
        self.assertEqual(1, floor("latest")[0])
        # A number with a leading zero is no release's, as floor.Release
        # holds; a zero alone is a number.
        for tag in ["v03.4.0", "v3.04.0", "v3.4.00", "v00.4.0"]:
            with self.subTest(tag=tag):
                status, err = floor(tag)
                self.assertEqual(1, status)
                self.assertIn("not a release's version", err)
        self.assertEqual((0, ""), floor("v3.4.0", "0.1.0\n"))
        self.assertEqual((0, ""), floor("v10.0.0"))

    def test_numbers_of_more_than_nine_digits_fail(self):
        # As floor.Release holds: awk reads a longer number as a float,
        # which rounds, and no release has one.
        self.assertEqual((0, ""), floor("v999999999.0.0"))
        for tag in ["v1000000000.0.0", "v3.99999999999999999999.0", "v3.4.18446744073709551617"]:
            with self.subTest(tag=tag):
                status, err = floor(tag)
                self.assertEqual(1, status)
                self.assertIn("not a release's version", err)
        status, err = floor("v3.4.0", "3.3.1000000000\n")
        self.assertEqual(1, status)
        self.assertIn("not one release version", err)

    def test_the_committed_floor_is_read_by_default(self):
        self.assertEqual("3.3.0\n", FILE.read_text())
        self.assertEqual(0, subprocess.run(["sh", str(FLOOR), "v3.3.0"], capture_output=True).returncode)
        self.assertEqual(1, subprocess.run(["sh", str(FLOOR), "v3.2.3"], capture_output=True).returncode)

    def test_the_release_runs_it(self):
        # Before anything is built or tagged: release.yml's check job, and
        # tag.sh against main's floor.
        workflow = (ROOT / ".github/workflows/release.yml").read_text()
        check = workflow[workflow.index("  check:"):workflow.index("  binaries:")]
        self.assertIn('deploy/release/floor.sh "$GITHUB_REF_NAME"', check)
        tag = (ROOT / "deploy/release/tag.sh").read_text()
        self.assertIn("deploy/release/floor.sh \"$tag\" -", tag)
        self.assertLess(tag.index("floor.sh"), tag.index("git tag --annotate"))


if __name__ == "__main__":
    unittest.main()
