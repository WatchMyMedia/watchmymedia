"""The image's entrypoint runs the program's own commands by name alone.

A Kubernetes manifest gives the container args: ["worker"], which the
entrypoint runs as watchmymedia worker; any other command runs as it is.
Run as PUID=0, the entrypoint needs nothing but sh, so it runs here; the
image's own run, as another user, is deploy/ci/docker-smoke.sh's.
"""
import os
import pathlib
import re
import stat
import subprocess
import tempfile
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
ENTRYPOINT = ROOT / 'deploy' / 'entrypoint.sh'
MAIN = ROOT / 'server' / 'cmd' / 'server' / 'main.go'


def entrypoint_commands():
    """The commands the entrypoint's case hands to the program."""
    text = ENTRYPOINT.read_text()
    case = re.search(r'case "\$\{1:-\}" in\n\s*([^)]*)\)\n\s*set -- watchmymedia "\$@"', text)
    if not case:
        raise AssertionError('the entrypoint has no case for the program\'s commands')
    return sorted(word.strip() for word in case.group(1).split('|'))


def program_commands():
    """The commands server/cmd/server/main.go's run takes."""
    body = MAIN.read_text().split('func run(args []string) error {', 1)[1].split('\n}\n', 1)[0]
    return sorted(set(re.findall(r'"([a-z-]+)"', ' '.join(re.findall(r'(?m)^\tcase (.*):$', body)))))


class EntrypointTest(unittest.TestCase):
    def test_the_commands_are_the_programs(self):
        self.assertEqual(entrypoint_commands(), program_commands())

    def run_entrypoint(self, *args, env=None):
        with tempfile.TemporaryDirectory() as tmp:
            tmp = pathlib.Path(tmp)
            bin_dir = tmp / 'bin'
            bin_dir.mkdir()
            # A stand-in for the program, which says what it was given.
            program = bin_dir / 'watchmymedia'
            program.write_text('#!/bin/sh\necho "watchmymedia $*"\n')
            program.chmod(program.stat().st_mode | stat.S_IXUSR)
            values = dict(os.environ, PATH=f'{bin_dir}:{os.environ["PATH"]}', PUID='0',
                          WATCHMYMEDIA_DATA_DIR=str(tmp / 'config'), WATCHMYMEDIA_TRANSCODE_DIR=str(tmp / 'transcode'))
            values.pop('WATCHMYMEDIA_WORKER_DIR', None)
            values.update(env or {})
            result = subprocess.run(['sh', str(ENTRYPOINT), *args], env=values, capture_output=True, text=True, timeout=10)
            self.assertEqual(result.returncode, 0, result.stderr)
            made = sorted(p.name for p in tmp.iterdir() if p.is_dir() and p.name != 'bin')
            return result.stdout.strip(), made

    def test_a_command_of_the_programs_runs_it(self):
        for args in (['worker'], ['version'], ['backup', '/config/backups/a.tar.gz']):
            with self.subTest(args=args):
                out, _ = self.run_entrypoint(*args)
                self.assertEqual(out, 'watchmymedia ' + ' '.join(args))

    def test_other_commands_run_as_they_are(self):
        out, _ = self.run_entrypoint('watchmymedia', 'worker')
        self.assertEqual(out, 'watchmymedia worker')
        out, _ = self.run_entrypoint('echo', 'worker')
        self.assertEqual(out, 'worker')
        out, _ = self.run_entrypoint('sh', '-c', 'echo "$0"', 'serve')
        self.assertEqual(out, 'serve')

    def test_a_workers_folder_is_made(self):
        _, made = self.run_entrypoint('version')
        self.assertEqual(made, ['config', 'transcode'])
        with tempfile.TemporaryDirectory() as work:
            folder = pathlib.Path(work) / 'worker'
            self.run_entrypoint('version', env={'WATCHMYMEDIA_WORKER_DIR': str(folder)})
            self.assertTrue(folder.is_dir())


if __name__ == '__main__':
    unittest.main()
