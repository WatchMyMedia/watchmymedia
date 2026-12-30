"""Tests for embed-notes.sh, which every build of the server runs before go
build: python3 -I -m unittest discover -s deploy/release -p '*_test.py'"""

import pathlib
import shutil
import subprocess
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
CHANGELOG = """# Changelog

## 1.2.3

An intro that wraps
  onto a second line.

- One item

## 1.2.2

- An older item
"""


class EmbedNotesTest(unittest.TestCase):
    def setUp(self):
        # A tree of its own, laid out as the repository is, so the test
        # never writes into the checkout's notes folder.
        self.tree = pathlib.Path(tempfile.mkdtemp())
        self.addCleanup(shutil.rmtree, self.tree)
        release = self.tree / "deploy/release"
        release.mkdir(parents=True)
        for name in ("embed-notes.sh", "notes.sh"):
            shutil.copy(ROOT / "deploy/release" / name, release / name)
        self.notes = self.tree / "server/internal/updates/notes"
        self.notes.mkdir(parents=True)
        (self.notes / ".gitkeep").write_text("")
        (self.tree / "CHANGELOG.md").write_text(CHANGELOG)

    def embed(self, version, check=True):
        return subprocess.run(["sh", str(self.tree / "deploy/release/embed-notes.sh"), version],
                              capture_output=True, text=True, check=check)

    def kept(self):
        return sorted(p.name for p in self.notes.iterdir())

    def test_a_release_gets_the_section_notes_sh_prints(self):
        self.embed("v1.2.3")
        self.assertEqual([".gitkeep", "1.2.3.md"], self.kept())
        printed = subprocess.run(["sh", str(self.tree / "deploy/release/notes.sh"), "v1.2.3"],
                                 capture_output=True, text=True, check=True).stdout
        self.assertEqual(printed, (self.notes / "1.2.3.md").read_text())
        self.assertEqual("An intro that wraps onto a second line.\n\n- One item\n", printed)

    def test_a_pre_release_gets_the_release_it_leads_to(self):
        for version in ("v1.2.3-rc.1", "1.2.3-beta.2"):
            self.embed(version)
            self.assertEqual([".gitkeep", "1.2.3.md"], self.kept(), version)

    def test_a_checkout_with_windows_line_endings_gets_the_same(self):
        self.embed("v1.2.3")
        unix = (self.notes / "1.2.3.md").read_bytes()
        (self.tree / "CHANGELOG.md").write_bytes(CHANGELOG.replace("\n", "\r\n").encode())
        self.embed("v1.2.3")
        self.assertEqual(unix, (self.notes / "1.2.3.md").read_bytes())

    def test_a_development_build_gets_none_and_loses_an_earlier_one(self):
        for version in ("dev", "", "v1.2.3-4-gabc1234", "v1.2.3-dirty", "v1.02.3", "v1.2.3-rc"):
            self.embed("v1.2.3")
            self.embed(version)
            self.assertEqual([".gitkeep"], self.kept(), version)

    def test_a_release_with_no_section_gets_none_and_says_so(self):
        self.embed("v1.2.3")
        result = self.embed("v9.9.9")
        self.assertEqual([".gitkeep"], self.kept())
        self.assertIn("no notes for 9.9.9", result.stderr)

    def test_a_section_that_cant_be_read_stops_the_build(self):
        # A heading with nothing under it is a section notes.sh refuses.
        (self.tree / "CHANGELOG.md").write_text(CHANGELOG.replace("## 1.2.2\n", "## 1.2.4\n\n## 1.2.2\n"))
        self.embed("v1.2.3")
        result = self.embed("v1.2.4", check=False)
        self.assertNotEqual(0, result.returncode)
        self.assertEqual([".gitkeep"], self.kept())
        self.assertIn("could not read it", result.stderr)
        self.assertIn("is empty", result.stderr)
        # A notes.sh that fails, with the section there, stops it too.
        (self.tree / "deploy/release/notes.sh").write_text("#!/bin/sh\nexit 1\n")
        result = self.embed("v1.2.3", check=False)
        self.assertNotEqual(0, result.returncode)
        self.assertEqual([".gitkeep"], self.kept())

    def test_no_changelog_stops_a_release_build(self):
        (self.tree / "CHANGELOG.md").unlink()
        result = self.embed("v1.2.3", check=False)
        self.assertNotEqual(0, result.returncode)
        self.assertIn("no CHANGELOG.md", result.stderr)
        self.embed("dev")


if __name__ == "__main__":
    unittest.main()
