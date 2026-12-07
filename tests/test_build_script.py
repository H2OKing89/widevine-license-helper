"""Offline checks for scripts/build.sh. Skipped when Go or the selected toolchain is unavailable."""
import fcntl
import hashlib
import os
from pathlib import Path
import platform
import re
import shutil
import signal
import stat
import subprocess
import tempfile
import textwrap
import time
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = ROOT / 'scripts' / 'build.sh'
NAME = 'widevine-license-helper'
OUTPUTS = (NAME, f'{NAME}.sha256', 'BUILDINFO.txt')
CHECK = b'{"version":1,"message":"check","data":{"api":"widevine"}}\n'
CHECK_OK = b'{"version":1,"message":"check_ok","data":{"api":"widevine","capabilities":["cache"],"contract":1}}\n'
SENTINEL = b'synthetic sentinel - must not change\n'
# Git commands for synthetic fixtures ignore the user's global and system configuration.
ISOLATED_GIT = {'GIT_CONFIG_GLOBAL': os.devnull, 'GIT_CONFIG_NOSYSTEM': '1'}


def offline_env(**overrides):
    """The caller's environment with toolchain and module downloads disabled."""
    env = dict(os.environ)
    env['GOPROXY'] = 'off'
    env.update(overrides)
    return env


def go_version(gotoolchain: str):
    """The Go version GOTOOLCHAIN selects, if available without downloading; else None."""
    if shutil.which('go') is None:
        return None
    try:
        probe = subprocess.run(['go', 'env', 'GOVERSION'], cwd=ROOT, env=offline_env(GOTOOLCHAIN=gotoolchain),
                               capture_output=True, timeout=120)
    except (OSError, subprocess.TimeoutExpired):
        return None
    if probe.returncode != 0:
        return None
    return probe.stdout.decode().strip() or None


def version_tuple(version: str):
    """(major, minor, patch) from 'go1.26.11', 'go1.26' or '1.26'; prerelease suffixes are ignored."""
    m = re.match(r'(?:go)?(\d+)\.(\d+)(?:\.(\d+))?', version)
    return (int(m[1]), int(m[2]), int(m[3] or 0)) if m else None


def go_directive():
    m = re.search(r'(?m)^go\s+(\S+)\s*$', (ROOT / 'go.mod').read_text(encoding='utf-8'))
    return m[1] if m else None


def module_minimum_go():
    directive = go_directive()
    return version_tuple(directive) if directive else None


def toolchain_available() -> bool:
    return shutil.which('bash') is not None and go_version(os.environ.get('GOTOOLCHAIN', 'go1.26.11')) is not None


def sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def snapshot(path: Path):
    """Names, types, sizes, inodes and mtimes of path and everything under it (no symlinks followed)."""
    if not os.path.lexists(path):
        return None
    entries = []
    for dirpath, dirnames, filenames in os.walk(path):
        for name in [''] + dirnames + filenames:
            p = Path(dirpath, name) if name else Path(dirpath)
            st = os.lstat(p)
            entries.append((str(p.relative_to(path)), stat.S_IFMT(st.st_mode), st.st_size, st.st_ino, st.st_mtime_ns))
    return sorted(entries)


def fixture_git(repo: Path, *args):
    subprocess.run(['git', '-c', 'user.name=Synthetic', '-c', 'user.email=synthetic@example.invalid',
                    '-c', 'commit.gpgsign=false', '-c', 'core.hooksPath=' + os.devnull, *args],
                   cwd=repo, check=True, capture_output=True, timeout=60, env={**os.environ, **ISOLATED_GIT})


def read_without_symlinks(base: Path, *parts: str) -> bytes:
    """Read base/parts..., refusing a symlink at any component below base."""
    fds = [os.open(base, os.O_RDONLY | os.O_DIRECTORY)]
    try:
        for name in parts[:-1]:
            fds.append(os.open(name, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW, dir_fd=fds[-1]))
        fds.append(os.open(parts[-1], os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=fds[-1]))
        if not stat.S_ISREG(os.fstat(fds[-1]).st_mode):
            raise ValueError(f'{base.joinpath(*parts)} is not a regular file')
        with os.fdopen(os.dup(fds[-1]), 'rb') as f:
            return f.read()
    except OSError as e:
        # ELOOP (symlink leaf) or ENOTDIR (symlinked directory) under O_NOFOLLOW
        raise ValueError(f'{base.joinpath(*parts)}: refused ({e.strerror})') from e
    finally:
        for fd in fds:
            os.close(fd)


def make_fixture(repo: Path, source_root: Path = ROOT) -> Path:
    """A synthetic Git repository for the build script.

    Only scripts/build.sh is taken from source_root, and only if neither
    `scripts` nor `build.sh` is a symlink and build.sh is a regular file
    (source_root itself is used as given). go.mod and the program are
    synthetic; no other file from source_root is read or copied. Nothing is
    created if the script is refused.
    """
    content = read_without_symlinks(source_root, 'scripts', 'build.sh')
    files = {
        'scripts/build.sh': content,
        'go.mod': f'module synthetic.invalid/buildfixture\n\ngo {go_directive()}\n'.encode(),
        f'cmd/{NAME}/main.go': b'package main\n\nfunc main() {}\n',
    }
    for rel, data in files.items():
        path = repo / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)
    (repo / 'scripts' / 'build.sh').chmod(0o755)
    fixture_git(repo, 'init', '-q')
    fixture_git(repo, 'add', '-A')
    fixture_git(repo, 'commit', '-q', '--no-verify', '-m', 'synthetic fixture')
    return repo


def synthetic_set(out: Path, binary: bytes):
    """Write a complete, self-consistent output set with the given synthetic binary."""
    out.mkdir(parents=True, exist_ok=True)
    digest = hashlib.sha256(binary).hexdigest()
    (out / NAME).write_bytes(binary)
    (out / f'{NAME}.sha256').write_text(f'{digest}  {NAME}\n', encoding='utf-8')
    (out / 'BUILDINFO.txt').write_text(f'source_commit: unknown\nbinary_sha256: {digest}\n', encoding='utf-8')
    return {name: ((out / name).read_bytes(), os.lstat(out / name).st_ino) for name in OUTPUTS}


@unittest.skipUnless(toolchain_available(), 'Go toolchain for scripts/build.sh is not available offline')
class BuildScript(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        self.out = self.tmp / 'out'
        self.outside = self.tmp / 'outside'
        self.outside.mkdir()

    def run_script(self, *args, env=None, script=SCRIPT, **kwargs):
        return subprocess.run(['bash', str(script), *args], cwd=ROOT, env=env or offline_env(),
                              capture_output=True, timeout=600, **kwargs)

    def verify(self, out):
        return self.run_script('--verify', str(out))

    def start_script(self, *args, env=None):
        """Start a build in its own process group; it is killed and reaped at cleanup if still running."""
        proc = subprocess.Popen(['bash', str(SCRIPT), *args], cwd=ROOT, env=env or offline_env(),
                                stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, start_new_session=True)
        self.addCleanup(self.reap, proc)
        return proc

    @staticmethod
    def reap(proc):
        try:
            if proc.poll() is None:
                try:
                    os.killpg(proc.pid, signal.SIGKILL)
                except ProcessLookupError:
                    pass
                proc.wait()
        finally:
            if proc.stderr is not None:
                proc.stderr.close()

    def finish(self, procs):
        results = []
        for proc in procs:
            _, err = proc.communicate(timeout=600)
            results.append((proc.returncode, err))
        return results

    def sentinel(self, name='sentinel'):
        path = self.outside / name
        path.write_bytes(SENTINEL)
        return path

    def assert_refused(self, result):
        self.assertEqual(result.returncode, 2, result.stderr.decode(errors='replace'))
        self.assertIn(b'refusing', result.stderr)

    def assert_no_staging(self, out):
        if out.exists():
            self.assertEqual([p.name for p in out.iterdir() if p.name.startswith('.')], [])

    def assert_complete_build(self, out):
        self.assertEqual((out / f'{NAME}.sha256').read_text(encoding='utf-8'), f'{sha256(out / NAME)}  {NAME}\n')
        for name in OUTPUTS:
            self.assertTrue(stat.S_ISREG(os.lstat(out / name).st_mode), name)
        self.assert_no_staging(out)
        result = self.verify(out)
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))

    def assert_set_unchanged(self, out, before):
        self.assertEqual(sorted(p.name for p in out.iterdir() if not p.name.startswith('.')), sorted(before))
        for name, (content, inode) in before.items():
            self.assertEqual((out / name).read_bytes(), content, name)
            self.assertEqual(os.lstat(out / name).st_ino, inode, name)

    # --- wrappers that simulate other processes ---------------------------------

    def wrapped_env(self, name: str, body: str, env=None, **extra):
        """Environment whose PATH starts with a shell wrapper for command `name`."""
        wrapper = self.tmp / f'wrapper-{name}'
        wrapper.mkdir(exist_ok=True)
        tool = wrapper / name
        tool.write_text('#!/bin/sh\n' + textwrap.dedent(body), encoding='utf-8')
        tool.chmod(0o755)
        env = dict(env or offline_env())
        env.update(extra)
        env['PATH'] = f'{wrapper}{os.pathsep}{env.get("PATH", "")}'
        return env

    def race_env(self, link: Path, target: Path):
        """A `go` wrapper that creates link -> target when `go build` starts."""
        return self.wrapped_env('go', '''\
            if [ "$1" = build ]; then ln -s "$RACE_TARGET" "$RACE_LINK" || exit 99; fi
            exec "$REAL_GO" "$@"
            ''', REAL_GO=shutil.which('go') or 'go', RACE_LINK=str(link), RACE_TARGET=str(target))

    def failing_mv_env(self, name: str):
        """An `mv` wrapper that fails when publishing staged output `name`."""
        return self.wrapped_env('mv', '''\
            if [ "$1" = -f ] && [ "$2" = -T ]; then
                case "$(basename "$(dirname "$3")")" in
                    .build-*) [ "$(basename "$3")" = "$FAIL_MV_NAME" ] && exit 1 ;;
                esac
            fi
            exec "$REAL_MV" "$@"
            ''', REAL_MV=shutil.which('mv') or '/bin/mv', FAIL_MV_NAME=name)

    def signal_env(self, tool: str, pattern: str, sig: str, env=None):
        """A wrapper for `tool` (mv or ln) that runs it and then, if the call matches
        `pattern` ('SRCDIR|DSTDIR|NAME' shell glob on the basenames of the source's
        directory, the destination's directory and the destination), sends `sig` to
        the build script, simulating an interruption just after that step."""
        return self.wrapped_env(tool, '''\
            "$REAL_TOOL" "$@"; rc=$?
            for last; do :; done
            eval "src=\\${$(($# - 1))}"
            case "$(basename "$(dirname "$src")")|$(basename "$(dirname "$last")")|$(basename "$last")" in
                $SIG_PATTERN) kill -s "$SIG_NAME" "$PPID" ;;
            esac
            exit $rc
            ''', env=env, REAL_TOOL=shutil.which(tool) or tool, SIG_PATTERN=pattern, SIG_NAME=sig)

    # --- basic build ---------------------------------------------------------------

    def test_script_directory_ending_in_newline_resolves_root(self):
        root = self.tmp / 'script-root'
        script_dir = root / 'scripts\n'
        script_dir.mkdir(parents=True)
        script = script_dir / 'build.sh'
        shutil.copy2(SCRIPT, script)
        result = subprocess.run(['bash', str(script), '--verify'], cwd=ROOT,
                                env=offline_env(), capture_output=True, timeout=600)
        self.assertEqual(result.returncode, 1)
        self.assertIn(f'incomplete: {root}/dist is not a directory'.encode(), result.stderr)

    def test_newline_paths_do_not_publish_to_a_sibling(self):
        sibling = self.tmp / 'destination'
        sibling.mkdir()
        for name in OUTPUTS:
            (sibling / name).write_bytes(SENTINEL)
        before = {name: ((sibling / name).read_bytes(), os.lstat(sibling / name).st_ino)
                  for name in OUTPUTS}

        # The destination's trailing newline must survive both resolution and
        # re-resolution; --force must not replace entries in its sibling.
        requested = self.tmp / 'destination\n'
        requested.mkdir()
        result = self.run_script('--force', str(requested))
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        self.assert_complete_build(requested)
        self.assert_set_unchanged(sibling, before)

        # Resolve a symlink whose target ends in a newline, too.
        alias = self.tmp / 'alias'
        alias.symlink_to(requested, target_is_directory=True)
        result = self.run_script('--force', str(alias))
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        self.assert_complete_build(requested)
        self.assert_set_unchanged(sibling, before)

        # basename and dirname must also preserve newlines for a path to create.
        nested = self.tmp / 'new parent\n' / 'child\n'
        result = self.run_script(str(nested))
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        self.assert_complete_build(nested)

    def test_build_records_hash_and_toolchain_and_is_reproducible(self):
        first = self.run_script(str(self.out))
        self.assertEqual(first.returncode, 0, first.stderr.decode(errors='replace'))
        self.assert_complete_build(self.out)
        digest = sha256(self.out / NAME)

        info = (self.out / 'BUILDINFO.txt').read_text(encoding='utf-8')
        self.assertRegex(info, r'(?m)^source_commit: ([0-9a-f]{40}(-dirty)?|unknown)$')
        self.assertIn('source_check: git status, and go list build inputs compared with HEAD by raw bytes, before and after the build; '
                      'not proof of the exact compiled source\n', info)
        self.assertIn(f'binary_sha256: {digest}\n', info)
        self.assertIn('-trimpath=true', info)
        self.assertNotIn(str(self.tmp), info)
        gotoolchain = os.environ.get('GOTOOLCHAIN', 'go1.26.11')
        if gotoolchain.startswith('go') and gotoolchain[2:3].isdigit():
            self.assertIn(f'{NAME}: {gotoolchain.split("+")[0]}\n', info)

        refused = self.run_script(str(self.out))
        self.assert_refused(refused)
        self.assertIn(b'--force', refused.stderr)
        self.assertEqual(sha256(self.out / NAME), digest)

        again = self.run_script('--force', str(self.out))
        self.assertEqual(again.returncode, 0, again.stderr.decode(errors='replace'))
        self.assertEqual(sha256(self.out / NAME), digest, 'build is not reproducible')
        self.assert_complete_build(self.out)

        if platform.system() == 'Linux':
            check = subprocess.run([str(self.out / NAME)], input=CHECK, capture_output=True,
                                   env={'PATH': '/usr/bin:/bin'}, timeout=30)
            self.assertEqual((check.returncode, check.stdout, check.stderr), (0, CHECK_OK, b''))

    def test_verify_detects_every_mixed_or_incomplete_set(self):
        old = self.tmp / 'old'
        synthetic_set(old, b'old synthetic binary\n')
        self.assertEqual(self.verify(old).returncode, 0)
        new = self.tmp / 'new'
        synthetic_set(new, b'new synthetic binary\n')
        for mixed in range(1, 7):  # every combination of old and new files except all-old and all-new
            with self.subTest(mixed=mixed):
                out = self.tmp / f'mixed-{mixed}'
                out.mkdir()
                for i, name in enumerate(OUTPUTS):
                    shutil.copyfile((new if mixed >> i & 1 else old) / name, out / name)
                result = self.verify(out)
                self.assertEqual(result.returncode, 1, result.stderr.decode(errors='replace'))
                self.assertIn(b'incomplete', result.stderr)
        for missing in OUTPUTS:
            with self.subTest(missing=missing):
                out = self.tmp / f'missing-{missing}'
                synthetic_set(out, b'old synthetic binary\n')
                (out / missing).unlink()
                self.assertEqual(self.verify(out).returncode, 1)

    def test_verify_requires_exactly_one_matching_hash_line(self):
        digest = hashlib.sha256(b'old synthetic binary\n').hexdigest()
        other = hashlib.sha256(b'other\n').hexdigest()
        cases = {
            'duplicate': f'binary_sha256: {digest}\nbinary_sha256: {digest}\n',
            'contradiction-after': f'binary_sha256: {digest}\nbinary_sha256: {other}\n',
            'contradiction-before': f'binary_sha256: {other}\nbinary_sha256: {digest}\n',
            'only-other': f'binary_sha256: {other}\n',
            'empty-value': 'binary_sha256: \n',
        }
        for label, info in cases.items():
            with self.subTest(buildinfo=label):
                out = self.tmp / f'info-{label}'
                synthetic_set(out, b'old synthetic binary\n')
                (out / 'BUILDINFO.txt').write_text(f'source_commit: unknown\n{info}', encoding='utf-8')
                result = self.verify(out)
                self.assertEqual(result.returncode, 1, result.stderr.decode(errors='replace'))
                self.assertIn(b'BUILDINFO.txt does not describe', result.stderr)
        accepted = self.tmp / 'sum-generated'
        synthetic_set(accepted, b'old synthetic binary\n')
        self.assertEqual((accepted / f'{NAME}.sha256').read_bytes(), f'{digest}  {NAME}\n'.encode())
        self.assertEqual(self.verify(accepted).returncode, 0)              # the generated line is accepted
        for label, extra in (('second-line', f'{other}  other\n'), ('blank-line', '\n'), ('no-newline', None),
                             ('nul-appended', '\0'), ('nul-and-newline', '\0\n')):
            with self.subTest(sha256_file=label):
                out = self.tmp / f'sum-{label}'
                synthetic_set(out, b'old synthetic binary\n')
                line = f'{digest}  {NAME}'
                (out / f'{NAME}.sha256').write_text(line if extra is None else f'{line}\n{extra}', encoding='utf-8')
                self.assertEqual(self.verify(out).returncode, 1)

    def test_verify_fails_closed_while_a_publication_is_unresolved(self):
        synthetic_set(self.out, b'old synthetic binary\n')
        (self.out / '.build-AbC123').mkdir()
        result = self.verify(self.out)          # staged but never published: only a note
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        self.assertIn(b'note:', result.stderr)
        (self.out / '.build-AbC123' / '.publishing').write_bytes(b'')
        result = self.verify(self.out)          # publication started and never finished
        self.assertEqual(result.returncode, 1)
        self.assertIn(b'unresolved', result.stderr)

    def test_verify_waits_for_the_publication_lock(self):
        synthetic_set(self.out, b'old synthetic binary\n')
        fd = os.open(self.out, os.O_RDONLY | os.O_DIRECTORY)
        try:
            fcntl.flock(fd, fcntl.LOCK_EX)   # as a publishing run holds it
            proc = subprocess.Popen(['bash', str(SCRIPT), '--verify', str(self.out)], cwd=ROOT,
                                    stdout=subprocess.PIPE, stderr=subprocess.PIPE, start_new_session=True)
            self.addCleanup(self.reap, proc)
            time.sleep(1.0)
            self.assertIsNone(proc.poll(), 'verify read the set while the publication lock was held')
        finally:
            os.close(fd)
        out, err = proc.communicate(timeout=60)
        proc.stdout.close()
        self.assertEqual(proc.returncode, 0, err.decode(errors='replace'))
        self.assertIn(b'complete:', out)

    def test_verify_rejects_an_option_where_the_directory_belongs(self):
        synthetic_set(self.out, b'synthetic binary\n')
        for option in ('--force', '-x', '--verify'):
            with self.subTest(option=option):
                result = self.run_script('--verify', option)
                self.assertEqual(result.returncode, 2, result.stderr.decode(errors='replace'))
                self.assertIn(b'usage:', result.stderr)
                self.assertNotIn(b'incomplete', result.stderr)
        self.assertEqual(self.verify(self.out).returncode, 0)   # positive control

    @unittest.skipIf(os.geteuid() == 0, 'root can open any directory')
    def test_verify_reports_a_directory_it_cannot_open_as_incomplete(self):
        synthetic_set(self.out, b'synthetic binary\n')
        self.out.chmod(0o300)   # a directory, but not readable for the lock
        self.addCleanup(self.out.chmod, 0o700)
        result = self.verify(self.out)
        self.assertEqual(result.returncode, 1, result.stderr.decode(errors='replace'))
        self.assertIn(b'incomplete: cannot open', result.stderr)

    def test_verify_without_flock_is_refused_with_status_2(self):
        synthetic_set(self.out, b'synthetic binary\n')
        tools = self.tmp / 'tools-without-flock'
        tools.mkdir()
        for directory in os.environ.get('PATH', '').split(os.pathsep):
            if not os.path.isdir(directory):
                continue
            for entry in os.listdir(directory):
                link = tools / entry
                if entry != 'flock' and not os.path.lexists(link):
                    os.symlink(os.path.join(directory, entry), link)
        result = self.run_script('--verify', str(self.out), env=offline_env(PATH=str(tools)))
        self.assertEqual(result.returncode, 2, result.stderr.decode(errors='replace'))
        self.assertIn(b"refusing: util-linux 'flock' is required", result.stderr)

    # --- existing outputs ----------------------------------------------------------

    def test_existing_regular_file_is_never_overwritten_without_force(self):
        for name in OUTPUTS:
            with self.subTest(name=name):
                out = self.tmp / f'regular-{name}'
                out.mkdir()
                (out / name).write_bytes(SENTINEL)
                self.assert_refused(self.run_script(str(out)))
                self.assertEqual(sorted(p.name for p in out.iterdir()), [name])
                self.assertEqual((out / name).read_bytes(), SENTINEL)

    def test_symlinks_are_refused_even_with_force(self):
        for name in OUTPUTS:
            for force in ((), ('--force',)):
                for dangling in (False, True):
                    with self.subTest(name=name, force=force, dangling=dangling):
                        out = self.tmp / f'link-{name}-{bool(force)}-{dangling}'
                        out.mkdir()
                        target = self.outside / f'missing-{name}-{bool(force)}' if dangling else self.sentinel(f'target-{name}-{bool(force)}')
                        (out / name).symlink_to(target)
                        self.assert_refused(self.run_script(*force, str(out)))
                        self.assertEqual(os.readlink(out / name), str(target))
                        if dangling:
                            self.assertFalse(os.path.lexists(target))
                        else:
                            self.assertEqual(target.read_bytes(), SENTINEL)
                        self.assertEqual(sorted(p.name for p in out.iterdir()), [name])

    def test_force_replaces_the_entry_without_writing_through_it(self):
        self.out.mkdir()
        for name in OUTPUTS:
            # A hard link shares the inode: writing through would change the sentinel.
            os.link(self.sentinel(f'hard-{name}'), self.out / name)
        result = self.run_script('--force', str(self.out))
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        for name in OUTPUTS:
            self.assertEqual((self.outside / f'hard-{name}').read_bytes(), SENTINEL)
        self.assert_complete_build(self.out)

    def test_directory_at_output_path_is_refused_with_force(self):
        self.out.mkdir()
        (self.out / 'BUILDINFO.txt').mkdir()
        self.assert_refused(self.run_script('--force', str(self.out)))
        self.assertEqual(sorted(p.name for p in self.out.iterdir()), ['BUILDINFO.txt'])

    # --- outputs that appear during the build --------------------------------------

    def test_symlink_appearing_during_build_is_not_followed_and_is_rolled_back(self):
        for dangling in (False, True):
            with self.subTest(dangling=dangling):
                out = self.tmp / f'race-{dangling}'
                out.mkdir()
                target = self.outside / 'race-missing' if dangling else self.sentinel('race-target')
                # BUILDINFO.txt is published last, so the binary and hash must be rolled back.
                result = self.run_script(str(out), env=self.race_env(out / 'BUILDINFO.txt', target))
                self.assert_refused(result)
                self.assertIn(b'appeared during the build', result.stderr)
                self.assertEqual(sorted(p.name for p in out.iterdir()), ['BUILDINFO.txt'])
                self.assertEqual(os.readlink(out / 'BUILDINFO.txt'), str(target))
                if dangling:
                    self.assertFalse(os.path.lexists(target))
                else:
                    self.assertEqual(target.read_bytes(), SENTINEL)

    def test_force_replaces_symlink_appearing_during_build_without_following_it(self):
        self.out.mkdir()
        target = self.sentinel('race-force-target')
        result = self.run_script('--force', str(self.out), env=self.race_env(self.out / NAME, target))
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        self.assertEqual(target.read_bytes(), SENTINEL)
        self.assert_complete_build(self.out)

    # --- failed and interrupted publication -----------------------------------------

    def test_failed_forced_replacement_restores_the_previous_set(self):
        before = synthetic_set(self.out, b'old synthetic binary\n')
        result = self.run_script('--force', str(self.out), env=self.failing_mv_env('BUILDINFO.txt'))
        self.assert_refused(result)
        self.assertIn(b'rolled back', result.stderr)
        self.assert_set_unchanged(self.out, before)
        self.assert_no_staging(self.out)

    def test_forced_publication_keeps_a_private_link_to_each_new_file_until_it_ends(self):
        # While the last file is published, the files already published must still
        # have a second link in the staging directory, so their inodes can't be
        # freed and reused by another file while rollback may compare them.
        synthetic_set(self.out, b'old synthetic binary\n')
        record = self.outside / 'links.txt'
        env = self.wrapped_env('mv', '''\
            for last; do :; done
            if [ "$1" = -f ] && [ "$(basename "$last")" = BUILDINFO.txt ]; then
                case "$(basename "$(dirname "$3")")" in
                    .build-*) stat -c %h "$(dirname "$last")/$BIN_NAME" > "$RECORD"
                              ls "$(dirname "$3")/.ours" >> "$RECORD" ;;
                esac
            fi
            exec "$REAL_MV" "$@"
            ''', REAL_MV=shutil.which('mv') or '/bin/mv', RECORD=str(record), BIN_NAME=NAME)
        result = self.run_script('--force', str(self.out), env=env)
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        self.assertEqual(record.read_text(encoding='utf-8').split(), ['2', *sorted(OUTPUTS)])
        self.assertEqual(os.lstat(self.out / NAME).st_nlink, 1)   # released afterwards
        self.assert_complete_build(self.out)

    def test_failed_forced_publication_removes_an_incomplete_new_set(self):
        result = self.run_script('--force', str(self.out), env=self.failing_mv_env(f'{NAME}.sha256'))
        self.assert_refused(result)
        self.assertEqual(list(self.out.iterdir()), [])

    def test_failed_restoration_keeps_and_reports_the_backups(self):
        before = synthetic_set(self.out, b'old synthetic binary\n')
        # Publication of the hash fails; restoring the old binary then fails too,
        # because the restore never replaces an existing name and one appears.
        env = self.wrapped_env('ln', '''\
            for last; do :; done
            case "$1|$(basename "$(dirname "$3")")|$(basename "$last")" in
                "-P|.prev|$BLOCK_NAME") printf 'appeared\\n' > "$last" ;;
            esac
            exec "$REAL_LN" "$@"
            ''', env=self.failing_mv_env(f'{NAME}.sha256'), REAL_LN=shutil.which('ln') or '/bin/ln', BLOCK_NAME=NAME)
        result = self.run_script('--force', str(self.out), env=env)
        self.assertEqual(result.returncode, 1, result.stderr.decode(errors='replace'))
        stages = list(self.out.glob('.build-*'))
        self.assertEqual(len(stages), 1, 'staging directory with backups was not kept')
        self.assertIn(str(stages[0]).encode(), result.stderr)
        self.assertEqual((stages[0] / '.prev' / NAME).read_bytes(), before[NAME][0])   # backup kept
        self.assertFalse((stages[0] / '.ours').exists())                              # links released
        self.assertEqual((self.out / NAME).read_bytes(), b'appeared\n')                # never replaced
        for name in OUTPUTS[1:]:
            self.assertEqual((self.out / name).read_bytes(), before[name][0], name)
        self.assertEqual(self.verify(self.out).returncode, 1)

    def test_interruption_at_each_forced_publication_step_restores_the_previous_set(self):
        out_name = 'term-out'
        steps = [('ln', f'*|.prev|{name}') for name in OUTPUTS] + [('mv', f'.build-*|{out_name}|{name}') for name in OUTPUTS]
        for sig, code in (('TERM', 143), ('INT', 130), ('HUP', 129)):
            for tool, pattern in steps:
                with self.subTest(signal=sig, after=f'{tool} {pattern}'):
                    out = self.tmp / f'term-{sig}-{tool}-{pattern.rsplit("|", 1)[1]}' / out_name
                    before = synthetic_set(out, b'old synthetic binary\n')
                    result = self.run_script('--force', str(out), env=self.signal_env(tool, pattern, sig))
                    self.assertEqual(result.returncode, code, result.stderr.decode(errors='replace'))
                    self.assertIn(b'interrupted: publication was rolled back', result.stderr)
                    self.assert_set_unchanged(out, before)
                    self.assert_no_staging(out)
                    self.assertEqual(self.verify(out).returncode, 0)

    def test_interruption_at_each_publication_step_removes_this_runs_files(self):
        for name in OUTPUTS:
            with self.subTest(after=name):
                out = self.tmp / f'term-new-{name}' / 'out'
                out.mkdir(parents=True)
                result = self.run_script(str(out), env=self.signal_env('ln', f'.build-*|out|{name}', 'TERM'))
                self.assertIn(b'interrupted: publication was rolled back', result.stderr)
                self.assertEqual(result.returncode, 143, result.stderr.decode(errors='replace'))
                self.assertEqual(list(out.iterdir()), [])

    def test_interruption_during_the_build_leaves_the_destination_unchanged(self):
        before = synthetic_set(self.out, b'old synthetic binary\n')
        env = self.wrapped_env('go', '''\
            if [ "$1" = build ]; then kill -s TERM 0; sleep 5; fi
            exec "$REAL_GO" "$@"
            ''', REAL_GO=shutil.which('go') or 'go')
        result = self.run_script('--force', str(self.out), env=env, start_new_session=True)
        self.assertEqual(result.returncode, 143, result.stderr.decode(errors='replace'))
        self.assert_set_unchanged(self.out, before)
        self.assert_no_staging(self.out)

    def test_sigkill_during_publication_is_detected_by_verify(self):
        # No handler can run on SIGKILL: the set may be mixed and the staging
        # directory (with the previous set in .prev) is left behind.
        for i, name in enumerate(OUTPUTS):
            with self.subTest(killed_after=name):
                out = self.tmp / f'kill-{name}' / 'out'
                before = synthetic_set(out, b'old synthetic binary\n')
                result = self.run_script('--force', str(out), env=self.signal_env('mv', f'.build-*|out|{name}', 'KILL'))
                self.assertEqual(result.returncode, -signal.SIGKILL)
                stages = list(out.glob('.build-*'))
                self.assertEqual(len(stages), 1)
                self.assertEqual((stages[0] / '.prev' / NAME).read_bytes(), before[NAME][0])
                verified = self.verify(out)
                self.assertEqual(verified.returncode, 1)          # always, until resolved
                self.assertIn(b'unresolved', verified.stderr)
                self.assertIn(str(stages[0]).encode(), verified.stderr)
                # Without the marker only the hashes are left: complete only after the last step.
                shutil.rmtree(stages[0])
                self.assertEqual(self.verify(out).returncode, 0 if i == len(OUTPUTS) - 1 else 1)

    def test_killed_publication_of_identical_bytes_from_another_commit_is_unresolved(self):
        # Same source, two commits: -trimpath -buildvcs=false gives identical binaries,
        # so after the kill all three files agree on one hash but BUILDINFO names
        # the first commit while the second publication never finished.
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        out = self.tmp / 'identical' / 'out'
        first, _ = self.fixture_commit(script, str(out))
        old = {name: ((out / name).read_bytes(), os.lstat(out / name).st_ino) for name in OUTPUTS}
        fixture_git(repo, 'commit', '-q', '--allow-empty', '--no-verify', '-m', 'second commit, same source')
        env = self.signal_env('mv', f'.build-*|out|{NAME}.sha256', 'KILL', env=offline_env(**ISOLATED_GIT))
        result = self.run_script('--force', str(out), script=script, env=env)
        self.assertEqual(result.returncode, -signal.SIGKILL)
        for name in (NAME, f'{NAME}.sha256'):
            self.assertEqual((out / name).read_bytes(), old[name][0], name)      # same bytes...
            self.assertNotEqual(os.lstat(out / name).st_ino, old[name][1], name)  # ...new files
        self.assertEqual(os.lstat(out / 'BUILDINFO.txt').st_ino, old['BUILDINFO.txt'][1])
        self.assertIn(f'source_commit: {first}\n', (out / 'BUILDINFO.txt').read_text(encoding='utf-8'))
        verified = self.run_script('--verify', str(out), script=script)
        self.assertEqual(verified.returncode, 1, verified.stderr.decode(errors='replace'))
        self.assertIn(b'unresolved', verified.stderr)

    # --- other writers -----------------------------------------------------------------

    def test_rollback_never_deletes_an_entry_it_did_not_create(self):
        # While this run publishes, another process replaces the binary this run
        # just published and creates BUILDINFO.txt, so publication fails. The
        # rollback must remove only this run's own file (the hash).
        self.out.mkdir()
        env = self.wrapped_env('ln', '''\
            for last; do :; done
            if [ "$1" = -T ] && [ "$last" = "$OUT_DIR/BUILDINFO.txt" ]; then
                case "$(basename "$(dirname "$2")")" in
                    .build-*)
                        printf 'foreign binary\\n' > "$OTHER_TMP"
                        "$REAL_MV" -f -T "$OTHER_TMP" "$(dirname "$last")/$BIN_NAME"
                        printf 'foreign info\\n' > "$last" ;;
                esac
            fi
            exec "$REAL_LN" "$@"
            ''', REAL_LN=shutil.which('ln') or '/bin/ln', REAL_MV=shutil.which('mv') or '/bin/mv',
                               OTHER_TMP=str(self.outside / 'other.tmp'), BIN_NAME=NAME, OUT_DIR=str(self.out))
        result = self.run_script(str(self.out), env=env)
        self.assert_refused(result)
        self.assertEqual(sorted(p.name for p in self.out.iterdir()), ['BUILDINFO.txt', NAME])
        self.assertEqual((self.out / NAME).read_bytes(), b'foreign binary\n')
        self.assertEqual((self.out / 'BUILDINFO.txt').read_bytes(), b'foreign info\n')

    def test_forced_rollback_keeps_another_writers_entry_and_the_backup(self):
        before = synthetic_set(self.out, b'old synthetic binary\n')
        env = self.wrapped_env('mv', '''\
            for last; do :; done
            if [ "$1" = -f ] && [ "$(basename "$last")" = "$FAIL_NAME" ]; then
                case "$(basename "$(dirname "$3")")" in
                    .build-*)
                        printf 'foreign binary\\n' > "$OTHER_TMP"
                        "$REAL_MV" -f -T "$OTHER_TMP" "$(dirname "$last")/$BIN_NAME"
                        exit 1 ;;
                esac
            fi
            exec "$REAL_MV" "$@"
            ''', REAL_MV=shutil.which('mv') or '/bin/mv', OTHER_TMP=str(self.outside / 'other.tmp'),
                               FAIL_NAME=f'{NAME}.sha256', BIN_NAME=NAME)
        result = self.run_script('--force', str(self.out), env=env)
        self.assertEqual(result.returncode, 1, result.stderr.decode(errors='replace'))
        self.assertEqual((self.out / NAME).read_bytes(), b'foreign binary\n')
        stages = list(self.out.glob('.build-*'))
        self.assertEqual(len(stages), 1)
        self.assertIn(str(stages[0]).encode(), result.stderr)
        self.assertEqual((stages[0] / '.prev' / NAME).read_bytes(), before[NAME][0])
        self.assertEqual(self.verify(self.out).returncode, 1)

    # --- concurrency --------------------------------------------------------------------

    def test_concurrent_forced_builds_leave_one_consistent_set(self):
        # Different toolchains give different binaries, so a mixed set is detectable.
        minimum = module_minimum_go()
        versions = {tc: go_version(tc) for tc in ('go1.26.11', 'local')}
        parsed = [version_tuple(v) if v else None for v in versions.values()]
        if minimum is None or None in parsed or any(p < minimum for p in parsed) or len(set(versions.values())) < 2:
            self.skipTest(f'needs two different Go toolchains, both at least the go.mod minimum, available offline: {versions}')
        first = self.run_script(str(self.out), env=offline_env(GOTOOLCHAIN='local'))
        self.assertEqual(first.returncode, 0, first.stderr.decode(errors='replace'))
        procs = [self.start_script('--force', str(self.out), env=offline_env(GOTOOLCHAIN=tc))
                 for tc in ('go1.26.11', 'local', 'go1.26.11', 'local')]
        results = self.finish(procs)
        self.assertEqual([code for code, _ in results], [0, 0, 0, 0], results)
        self.assert_complete_build(self.out)
        built = subprocess.run(['go', 'version', str(self.out / NAME)], env=offline_env(GOTOOLCHAIN='go1.26.11'),
                               capture_output=True, check=True, timeout=120).stdout.split()[-1].decode()
        self.assertIn(f'{NAME}: {built}\n', (self.out / 'BUILDINFO.txt').read_text(encoding='utf-8'))

    def test_publication_waits_for_the_destination_lock(self):
        for force in ((), ('--force',)):
            with self.subTest(force=force):
                out = self.tmp / f'locked-{bool(force)}'
                out.mkdir()
                fd = os.open(out, os.O_RDONLY | os.O_DIRECTORY)
                try:
                    fcntl.flock(fd, fcntl.LOCK_EX)
                    proc = self.start_script(*force, str(out))
                    deadline = time.monotonic() + 300
                    while not any(out.glob('.build-*/BUILDINFO.txt')):
                        self.assertIsNone(proc.poll(), proc.stderr.read() if proc.poll() is not None else b'')
                        self.assertLess(time.monotonic(), deadline, 'build did not reach publication')
                        time.sleep(0.05)
                    time.sleep(0.5)
                    self.assertIsNone(proc.poll(), 'published while another holder had the lock')
                    self.assertEqual([p.name for p in out.iterdir() if not p.name.startswith('.')], [])
                finally:
                    os.close(fd)  # releases the lock
                (code, err), = self.finish([proc])
                self.assertEqual(code, 0, err.decode(errors='replace'))
                self.assert_complete_build(out)

    def test_concurrent_builds_publish_exactly_one_complete_set(self):
        procs = [self.start_script(str(self.out)) for _ in range(3)]
        results = self.finish(procs)
        codes = sorted(code for code, _ in results)
        self.assertEqual(codes, [0, 2, 2], results)
        self.assert_complete_build(self.out)
        self.assertEqual(sorted(p.name for p in self.out.iterdir()), sorted(OUTPUTS))

    # --- synthetic fixture -------------------------------------------------------------

    def test_fixture_copies_only_the_build_script_and_never_follows_symlinks(self):
        source = self.tmp / 'source'
        (source / 'scripts').mkdir(parents=True)
        shutil.copyfile(SCRIPT, source / 'scripts' / 'build.sh')
        secret = self.sentinel('secret')
        (source / 'untracked-notes.txt').write_bytes(SENTINEL)          # unrelated user file
        (source / 'scripts' / 'notes.txt').write_bytes(SENTINEL)
        (source / 'scripts' / 'linked.sh').symlink_to(secret)           # symlink to outside data
        (source / 'go.mod').symlink_to(secret)
        (source / 'cmd' / NAME).mkdir(parents=True)
        (source / 'cmd' / NAME / 'main.go').symlink_to(secret)

        repo = make_fixture(self.tmp / 'fixture', source_root=source)
        files = sorted(str(p.relative_to(repo)) for p in repo.rglob('*')
                       if p.is_file() and '.git' not in p.relative_to(repo).parts)
        self.assertEqual(files, sorted(['scripts/build.sh', 'go.mod', f'cmd/{NAME}/main.go']))
        for p in repo.rglob('*'):
            if not p.is_symlink() and p.is_file():
                self.assertNotIn(SENTINEL, p.read_bytes(), p)
            self.assertFalse(p.is_symlink(), p)

        (source / 'scripts' / 'build.sh').unlink()
        (source / 'scripts' / 'build.sh').symlink_to(SCRIPT)
        with self.assertRaises(ValueError):
            make_fixture(self.tmp / 'fixture-2', source_root=source)
        self.assertFalse(os.path.lexists(self.tmp / 'fixture-2'))

        # A symlinked parent directory is refused too, even if build.sh in it is regular.
        elsewhere = self.tmp / 'elsewhere'
        elsewhere.mkdir()
        (elsewhere / 'build.sh').write_bytes(SENTINEL)
        linked = self.tmp / 'source-linked-parent'
        linked.mkdir()
        (linked / 'scripts').symlink_to(elsewhere)
        with self.assertRaises(ValueError):
            make_fixture(self.tmp / 'fixture-3', source_root=linked)
        self.assertFalse(os.path.lexists(self.tmp / 'fixture-3'))
        self.assertEqual((elsewhere / 'build.sh').read_bytes(), SENTINEL)

        # A FIFO is refused without blocking.
        fifo_root = self.tmp / 'source-fifo'
        (fifo_root / 'scripts').mkdir(parents=True)
        os.mkfifo(fifo_root / 'scripts' / 'build.sh')
        with self.assertRaises(ValueError):
            make_fixture(self.tmp / 'fixture-4', source_root=fifo_root)

    # --- source status -----------------------------------------------------------------

    def fixture_commit(self, script, *args, env=None):
        out = Path(args[-1])
        result = self.run_script(*args, script=script, env=env or offline_env(**ISOLATED_GIT))
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        commit = re.search(r'(?m)^source_commit: (\S+)$', (out / 'BUILDINFO.txt').read_text(encoding='utf-8')).group(1)
        return commit, result.stderr

    def test_source_status_ignores_only_this_scripts_outputs(self):
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'

        def commit_of(*args):
            return self.fixture_commit(script, *args)[0]

        custom = repo / 'custom-out' / 'nested'      # untracked and not ignored
        self.assertNotIn('-dirty', commit_of(str(custom)))
        self.assertNotIn('-dirty', commit_of('--force', str(custom)))   # existing products
        shutil.rmtree(repo / 'custom-out')                              # would be an untracked change
        self.assertNotIn('-dirty', commit_of(str(repo)))                # outputs in the root
        self.assertNotIn('-dirty', commit_of('--force', str(repo)))
        for name in OUTPUTS:
            (repo / name).unlink()

        # An output directory that holds tracked source: its changes still count.
        source_dir = repo / 'cmd' / NAME
        self.assertNotIn('-dirty', commit_of(str(source_dir)))
        for name in OUTPUTS:
            (source_dir / name).unlink()
        with open(source_dir / 'main.go', 'a', encoding='utf-8') as main:
            main.write('\n// synthetic edit\n')
        self.assertTrue(commit_of(str(source_dir)).endswith('-dirty'))
        fixture_git(repo, 'checkout', '-q', '--', '.')
        for name in OUTPUTS:
            (source_dir / name).unlink()

        # An untracked file that is not one of the outputs counts, also next to the outputs.
        (custom).mkdir(parents=True)
        (custom / 'notes.txt').write_text('unrelated\n', encoding='utf-8')
        self.assertTrue(commit_of(str(custom)).endswith('-dirty'))
        shutil.rmtree(repo / 'custom-out')

        (repo / 'untracked-source.txt').write_text('pre-existing change\n', encoding='utf-8')
        self.assertTrue(commit_of('--force', str(custom)).endswith('-dirty'))
        fixture_git(repo, 'config', 'status.showUntrackedFiles', 'no')   # must not hide them
        self.assertTrue(commit_of('--force', str(custom)).endswith('-dirty'))
        (repo / 'untracked-source.txt').unlink()
        self.assertNotIn('-dirty', commit_of('--force', str(custom)))

        # Only this run's own staging directory is ignored (the builds above show
        # that); a pre-existing directory shaped like one, or a file named
        # .build-*, counts.
        (custom / '.build-ABCDEF').mkdir()
        (custom / '.build-ABCDEF' / NAME).write_text('not created by this run\n', encoding='utf-8')
        self.assertTrue(commit_of('--force', str(custom)).endswith('-dirty'))
        shutil.rmtree(custom / '.build-ABCDEF')
        (custom / '.build-abc123').mkdir()
        (custom / '.build-abc123' / NAME).write_text('staged\n', encoding='utf-8')
        (custom / '.build-notes').write_text('unrelated\n', encoding='utf-8')
        self.assertTrue(commit_of('--force', str(custom)).endswith('-dirty'))
        (custom / '.build-notes').unlink()
        self.assertTrue(commit_of('--force', str(custom)).endswith('-dirty'))   # .build-abc123 still counts
        shutil.rmtree(custom / '.build-abc123')

        # A tracked file with an output's name is source, not an output: its changes count.
        tracked_out = repo / 'tracked-out'
        tracked_out.mkdir()
        (tracked_out / 'BUILDINFO.txt').write_text('tracked\n', encoding='utf-8')
        fixture_git(repo, 'add', 'tracked-out/BUILDINFO.txt')
        fixture_git(repo, 'commit', '-q', '--no-verify', '-m', 'tracked file named like an output')
        shutil.rmtree(repo / 'custom-out')
        head = commit_of('--force', str(self.tmp / 'baseline'))
        self.assertNotIn('-dirty', head)                                # clean before the edit
        (tracked_out / 'BUILDINFO.txt').write_text('modified before the build\n', encoding='utf-8')
        self.assertTrue(commit_of('--force', str(tracked_out)).endswith('-dirty'))
        fixture_git(repo, 'checkout', '-q', '--', '.')
        for name in OUTPUTS[:2]:
            (tracked_out / name).unlink()
        self.assertNotIn('-dirty', commit_of('--force', str(custom)))

        # A status that can't be read is recorded as unknown, never as clean.
        (repo / '.git' / 'index').write_bytes(b'not an index')
        self.assertEqual(commit_of('--force', str(custom)), 'unknown')

    def test_ignored_files_the_build_compiles_count_but_other_ignored_files_dont(self):
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        (repo / '.gitignore').write_text('*.log\nlocal_*.go\n', encoding='utf-8')
        fixture_git(repo, 'add', '.gitignore')
        fixture_git(repo, 'commit', '-q', '--no-verify', '-m', 'ignore rules')
        out = self.tmp / 'out'

        (repo / 'scratch.log').write_text('ignored, not a build input\n', encoding='utf-8')
        commit, _ = self.fixture_commit(script, str(out))
        self.assertRegex(commit, r'^[0-9a-f]{40}$')                          # clean

        extra = repo / 'cmd' / NAME / 'local_extra.go'
        extra.write_text('package main\n\nvar localExtra = 1\n', encoding='utf-8')
        self.assertEqual(subprocess.run(['git', 'status', '--porcelain'], cwd=repo, capture_output=True,
                                        env={**os.environ, **ISOLATED_GIT}).stdout, b'')  # invisible to status
        commit, _ = self.fixture_commit(script, '--force', str(out))
        self.assertTrue(commit.endswith('-dirty'), commit)

        # A file excluded by a build constraint isn't compiled, so it doesn't count.
        extra.write_text('//go:build ignore\n\npackage main\n', encoding='utf-8')
        commit, _ = self.fixture_commit(script, '--force', str(out))
        self.assertRegex(commit, r'^[0-9a-f]{40}$')

        # An ignored file the build embeds counts.
        extra.write_text('package main\n\nimport _ "embed"\n\n//go:embed data.log\nvar data string\n', encoding='utf-8')
        (repo / 'cmd' / NAME / 'data.log').write_text('embedded\n', encoding='utf-8')
        fixture_git(repo, 'add', '-f', f'cmd/{NAME}/local_extra.go')
        fixture_git(repo, 'commit', '-q', '--no-verify', '-m', 'track the embedding file')
        commit, _ = self.fixture_commit(script, '--force', str(out))
        self.assertTrue(commit.endswith('-dirty'), commit)

    def test_index_flags_that_hide_edits_make_the_commit_unknown(self):
        main = Path('cmd', NAME, 'main.go')
        for flag in ('--assume-unchanged', '--skip-worktree'):
            with self.subTest(flag=flag):
                repo = make_fixture(self.tmp / f'repo{flag}')
                script = repo / 'scripts' / 'build.sh'
                fixture_git(repo, 'update-index', flag, str(main))
                # An edit that changes the program, hidden from git status by the flag.
                (repo / main).write_text('package main\n\nfunc main() { println("modified") }\n', encoding='utf-8')
                status = subprocess.run(['git', 'status', '--porcelain'], cwd=repo, capture_output=True,
                                        env={**os.environ, **ISOLATED_GIT})
                self.assertEqual(status.stdout, b'')                         # status hides it
                commit, stderr = self.fixture_commit(script, str(self.tmp / f'out{flag}'))
                self.assertEqual(commit, 'unknown')
                self.assertIn(b'assume-unchanged or skip-worktree', stderr)

    def test_build_inputs_are_compared_with_head_by_content(self):
        # With core.checkStat=minimal and core.trustctime=false, git status trusts
        # size and whole-second mtime, so a same-size edit with the old mtime is
        # invisible to it. No index flags are involved.
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        main = repo / 'cmd' / NAME / 'main.go'
        fixture_git(repo, 'config', 'core.checkStat', 'minimal')
        fixture_git(repo, 'config', 'core.trustctime', 'false')
        old = 1_000_000_000
        os.utime(main, (old, old))
        fixture_git(repo, 'update-index', '--really-refresh')
        commit, _ = self.fixture_commit(script, str(self.tmp / 'out'))
        self.assertRegex(commit, r'^[0-9a-f]{40}$')                          # clean before the edit

        original = main.read_bytes()
        edited = original.replace(b'func main() {}', b'func main(){ }')
        self.assertEqual(len(edited), len(original))
        self.assertNotEqual(edited, original)
        main.write_bytes(edited)
        os.utime(main, (old, old))
        status = subprocess.run(['git', 'status', '--porcelain'], cwd=repo, capture_output=True,
                                env={**os.environ, **ISOLATED_GIT})
        self.assertEqual(status.stdout, b'', 'precondition: git status should miss this edit')
        commit, _ = self.fixture_commit(script, '--force', str(self.tmp / 'out'))
        self.assertTrue(commit.endswith('-dirty'), commit)

    def test_compiled_bytes_hidden_by_attribute_normalization_are_not_clean(self):
        # *.txt is text to git: with LF committed, a CRLF working copy is normalized
        # back to the same blob, so git status sees no change, yet go:embed compiles
        # the CRLF bytes into the binary.
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        pkg = repo / 'cmd' / NAME
        (repo / '.gitattributes').write_text('*.txt text\n', encoding='utf-8')
        (pkg / 'data.txt').write_bytes(b'one\ntwo\n')
        (pkg / 'main.go').write_text('package main\n\nimport _ "embed"\n\n//go:embed data.txt\nvar data string\n\n'
                                     'func main() { print(data) }\n', encoding='utf-8')
        fixture_git(repo, 'add', '-A')
        fixture_git(repo, 'commit', '-q', '--no-verify', '-m', 'embed a text file')
        out = self.tmp / 'out'
        clean, _ = self.fixture_commit(script, str(out))
        self.assertRegex(clean, r'^[0-9a-f]{40}$')                       # positive control
        lf_binary = (out / NAME).read_bytes()
        self.assertIn(b'one\ntwo\n', lf_binary)

        (pkg / 'data.txt').write_bytes(b'one\r\ntwo\r\n')
        fixture_git(repo, 'add', '-A')                                    # normalized to the committed blob
        status = subprocess.run(['git', 'status', '--porcelain'], cwd=repo, capture_output=True,
                                env={**os.environ, **ISOLATED_GIT})
        self.assertEqual(status.stdout, b'', 'precondition: git status should see no change')
        commit, _ = self.fixture_commit(script, '--force', str(out))
        crlf_binary = (out / NAME).read_bytes()
        self.assertIn(b'one\r\ntwo\r\n', crlf_binary)                    # the compiled bytes changed
        self.assertNotEqual(crlf_binary, lf_binary)
        self.assertNotEqual(commit, clean)
        self.assertTrue(commit == f'{clean}-dirty' or commit == 'unknown', commit)

    @unittest.skipUnless(os.path.isdir('/proc/self'), 'needs /proc to identify the filter caller')
    def test_clean_filters_neither_hide_compiled_bytes_nor_run_for_the_comparison(self):
        # A clean filter that maps B back to A makes git see the committed blob; the
        # compiler still embeds B. The filter notes when git hash-object runs it.
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        pkg = repo / 'cmd' / NAME
        marker = self.outside / 'filter-runs'
        clean_filter = self.outside / 'clean-filter'
        clean_filter.write_text(textwrap.dedent(f'''\
            #!/bin/sh
            p=$PPID
            for _ in 1 2 3; do
                if tr '\\0' ' ' < /proc/$p/cmdline | grep -q hash-object; then echo run >> '{marker}'; fi
                p=$(awk '/^PPid:/ {{print $2}}' /proc/$p/status)
            done
            sed 's/B/A/'
            '''), encoding='utf-8')
        clean_filter.chmod(0o755)
        fixture_git(repo, 'config', 'filter.hide.clean', str(clean_filter))
        (repo / '.gitattributes').write_text('*.txt filter=hide\n', encoding='utf-8')
        (pkg / 'data.txt').write_bytes(b'A\n')
        (pkg / 'main.go').write_text('package main\n\nimport _ "embed"\n\n//go:embed data.txt\nvar data string\n\n'
                                     'func main() { print("embedded:" + data) }\n', encoding='utf-8')
        fixture_git(repo, 'add', '-A')
        fixture_git(repo, 'commit', '-q', '--no-verify', '-m', 'filtered embedded file')
        out = self.tmp / 'out'
        clean, _ = self.fixture_commit(script, str(out))
        self.assertRegex(clean, r'^[0-9a-f]{40}$')                       # positive control
        self.assertIn(b'embedded:', (out / NAME).read_bytes())

        (pkg / 'data.txt').write_bytes(b'B\n')
        fixture_git(repo, 'add', '-A')                                    # the filter maps it to the old blob
        status = subprocess.run(['git', 'status', '--porcelain'], cwd=repo, capture_output=True,
                                env={**os.environ, **ISOLATED_GIT})
        self.assertEqual(status.stdout, b'', 'precondition: git status should see no change')
        if marker.exists():
            marker.unlink()
        commit, _ = self.fixture_commit(script, '--force', str(out))
        self.assertNotEqual(commit, clean)
        self.assertTrue(commit == f'{clean}-dirty' or commit == 'unknown', commit)
        self.assertFalse(marker.exists(), 'the comparison ran the clean filter')

    def test_ignored_locally_replaced_module_sources_are_not_clean(self):
        # go.mod replaces a dependency with an ignored directory inside the
        # repository: its files are compiled, but belong to another module.
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        directive = go_directive()
        (repo / 'go.mod').write_text(f'module synthetic.invalid/buildfixture\n\ngo {directive}\n\n'
                                     'require synthetic.invalid/dep v0.0.0\n\n'
                                     'replace synthetic.invalid/dep => ./localdep\n', encoding='utf-8')
        (repo / 'cmd' / NAME / 'main.go').write_text('package main\n\nimport "synthetic.invalid/dep"\n\n'
                                                     'func main() { print(dep.Value) }\n', encoding='utf-8')
        (repo / '.gitignore').write_text('localdep/\n', encoding='utf-8')
        dep = repo / 'localdep'
        dep.mkdir()
        (dep / 'go.mod').write_text(f'module synthetic.invalid/dep\n\ngo {directive}\n', encoding='utf-8')
        (dep / 'dep.go').write_text('package dep\n\nconst Value = "value-A"\n', encoding='utf-8')
        fixture_git(repo, 'add', '-A')
        fixture_git(repo, 'commit', '-q', '--no-verify', '-m', 'locally replaced dependency')
        status = subprocess.run(['git', 'status', '--porcelain'], cwd=repo, capture_output=True,
                                env={**os.environ, **ISOLATED_GIT})
        self.assertEqual(status.stdout, b'', 'precondition: the ignored module is invisible to status')
        head = subprocess.run(['git', 'rev-parse', 'HEAD'], cwd=repo, capture_output=True, check=True,
                              env={**os.environ, **ISOLATED_GIT}).stdout.decode().strip()

        out = self.tmp / 'out'
        first, _ = self.fixture_commit(script, str(out))
        binary_a = (out / NAME).read_bytes()
        self.assertIn(b'value-A', binary_a)
        (dep / 'dep.go').write_text('package dep\n\nconst Value = "value-B"\n', encoding='utf-8')
        second, _ = self.fixture_commit(script, '--force', str(out))
        binary_b = (out / NAME).read_bytes()
        self.assertIn(b'value-B', binary_b)                               # the binary changed
        for commit in (first, second):
            self.assertTrue(commit == f'{head}-dirty' or commit == 'unknown', commit)

    def test_locally_replaced_modules_count_like_main_module_sources(self):
        directive = go_directive()
        for where in ('inside', 'outside'):
            with self.subTest(replacement=where):
                repo = make_fixture(self.tmp / f'repo-{where}')
                script = repo / 'scripts' / 'build.sh'
                dep = repo / 'localdep' if where == 'inside' else self.tmp / f'outsidedep-{where}'
                target = './localdep' if where == 'inside' else str(dep)
                (repo / 'go.mod').write_text(f'module synthetic.invalid/buildfixture\n\ngo {directive}\n\n'
                                             'require synthetic.invalid/dep v0.0.0\n\n'
                                             f'replace synthetic.invalid/dep => {target}\n', encoding='utf-8')
                (repo / 'cmd' / NAME / 'main.go').write_text('package main\n\nimport "synthetic.invalid/dep"\n\n'
                                                             'func main() { print(dep.Value()) }\n', encoding='utf-8')
                dep.mkdir()
                (dep / 'go.mod').write_text(f'module synthetic.invalid/dep\n\ngo {directive}\n\n// pad-a\n', encoding='utf-8')
                # The standard library is a dependency too; its files are never repository inputs.
                (dep / 'dep.go').write_text('package dep\n\nimport "strings"\n\n'
                                            'func Value() string { return strings.ToUpper("value-a") }\n', encoding='utf-8')
                # Same-size edits with the old mtime are invisible to git status here, so
                # only the content comparison of listed build inputs can see them.
                fixture_git(repo, 'config', 'core.checkStat', 'minimal')
                fixture_git(repo, 'config', 'core.trustctime', 'false')
                old = 1_000_000_000
                for name in ('go.mod', 'dep.go'):
                    os.utime(dep / name, (old, old))
                fixture_git(repo, 'add', '-A')
                fixture_git(repo, 'commit', '-q', '--no-verify', '-m', 'tracked local replacement')
                out = self.tmp / f'out-{where}'
                commit, _ = self.fixture_commit(script, str(out))
                self.assertIn(b'value-a', (out / NAME).read_bytes())
                if where == 'outside':
                    # Files outside the repository can't be checked against a commit.
                    self.assertTrue(commit.endswith('-dirty'), commit)
                    continue
                self.assertRegex(commit, r'^[0-9a-f]{40}$')                  # positive control: tracked and clean
                for rel, edit in (('dep.go', ('value-a', 'value-b')), ('go.mod', ('// pad-a', '// pad-b'))):
                    with self.subTest(edited=rel):
                        path = dep / rel
                        original = path.read_bytes()
                        path.write_bytes(original.replace(*(s.encode() for s in edit)))
                        os.utime(path, (old, old))
                        status = subprocess.run(['git', 'status', '--porcelain'], cwd=repo, capture_output=True,
                                                env={**os.environ, **ISOLATED_GIT})
                        self.assertEqual(status.stdout, b'', 'precondition: git status should miss this edit')
                        edited, _ = self.fixture_commit(script, '--force', str(out))
                        self.assertEqual(edited, f'{commit}-dirty')
                        # git checkout would trust the stale stat data, so restore the bytes directly.
                        path.write_bytes(original)
                        os.utime(path, (old, old))
                        restored, _ = self.fixture_commit(script, '--force', str(out))
                        self.assertEqual(restored, commit)

    def test_a_failed_build_input_listing_makes_the_commit_unknown(self):
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        env = self.wrapped_env('go', '''\
            [ "$1" = list ] && exit 1
            exec "$REAL_GO" "$@"
            ''', env=offline_env(**ISOLATED_GIT), REAL_GO=shutil.which('go') or 'go')
        commit, stderr = self.fixture_commit(script, str(self.tmp / 'out'), env=env)
        self.assertEqual(commit, 'unknown')
        self.assertIn(b'could not read the source status', stderr)

    def test_a_failed_content_comparison_makes_the_commit_unknown(self):
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        out = self.tmp / 'out'
        clean, _ = self.fixture_commit(script, str(out))
        self.assertRegex(clean, r'^[0-9a-f]{40}$')                       # positive control
        env = self.wrapped_env('git', '''\
            for a; do [ "$a" = hash-object ] && exit 1; done
            exec "$REAL_GIT" "$@"
            ''', env=offline_env(**ISOLATED_GIT), REAL_GIT=shutil.which('git') or 'git')
        commit, stderr = self.fixture_commit(script, '--force', str(out), env=env)
        self.assertEqual(commit, 'unknown')
        self.assertIn(b'could not read the source status', stderr)

    def test_a_failed_status_read_makes_the_commit_unknown(self):
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        out = self.tmp / 'out'
        clean, _ = self.fixture_commit(script, str(out))
        self.assertRegex(clean, r'^[0-9a-f]{40}$')                       # positive control
        # Fail only this script's own status read (its --untracked-files=all
        # call), not the git calls the Go toolchain makes, and emit a partial,
        # well-formed entry first: the entries read before the failure must not
        # be taken as a status. Other git subcommands run normally.
        env = self.wrapped_env('git', '''\
            for a; do [ "$a" = --untracked-files=all ] && { printf '?? partial\\0'; exit 1; }; done
            exec "$REAL_GIT" "$@"
            ''', env=offline_env(**ISOLATED_GIT), REAL_GIT=shutil.which('git') or 'git')
        commit, stderr = self.fixture_commit(script, '--force', str(out), env=env)
        self.assertEqual(commit, 'unknown')
        self.assertIn(b'could not read the source status', stderr)

    def test_source_change_during_the_build_is_recorded_as_unknown(self):
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        # The second edit changes a build input that is already modified before the build.
        for what, action in (('edit', 'printf "\\n// edited during build\\n" >> "$EDIT_FILE"'),
                             ('edit-again', 'printf "\\n// edited again during build\\n" >> "$EDIT_FILE"'),
                             ('commit', 'git -C "$EDIT_REPO" -c user.name=Synthetic -c user.email=synthetic@example.invalid '
                                        '-c commit.gpgsign=false commit -q --allow-empty --no-verify -m during-build')):
            with self.subTest(change=what):
                env = self.wrapped_env('go', f'''\
                    if [ "$1" = build ]; then {action}; fi
                    exec "$REAL_GO" "$@"
                    ''', env=offline_env(**ISOLATED_GIT), REAL_GO=shutil.which('go') or 'go',
                                       EDIT_FILE=str(repo / 'cmd' / NAME / 'main.go'), EDIT_REPO=str(repo))
                commit, stderr = self.fixture_commit(script, '--force', str(self.tmp / f'out-{what}'), env=env)
                self.assertEqual(commit, 'unknown')
                self.assertIn(b'source changed during the build', stderr)
                if what != 'edit':
                    fixture_git(repo, 'checkout', '-q', '--', '.')

    def test_source_root_with_newline_records_unknown(self):
        # The Go toolchain currently rejects package paths containing a newline.
        # Use a synthetic build result so the provenance check itself is tested.
        control = make_fixture(self.tmp / 'control')
        control_out = self.tmp / 'control-out'
        self.fixture_commit(control / 'scripts' / 'build.sh', str(control_out))
        env = self.wrapped_env('go', '''\
            if [ "$1" = build ]; then
                while [ "$#" -gt 0 ]; do
                    if [ "$1" = -o ]; then cp "$FAKE_BINARY" "$2"; exit $?; fi
                    shift
                done
                exit 1
            fi
            exec "$REAL_GO" "$@"
            ''', env=offline_env(**ISOLATED_GIT), REAL_GO=shutil.which('go') or 'go',
                               FAKE_BINARY=str(control_out / NAME))
        for dirname in ('repo\nname', 'repo\n'):
            with self.subTest(dirname=repr(dirname)):
                repo = make_fixture(self.tmp / dirname)
                script = repo / 'scripts' / 'build.sh'
                out = self.tmp / ('out-' + str(len(dirname)))
                commit, stderr = self.fixture_commit(script, str(out), env=env)
                self.assertEqual(commit, 'unknown')
                self.assertIn(b'source path contains a newline', stderr)

    def test_status_paths_with_newlines_cannot_hide_a_change(self):
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        (repo / 'a').write_text('first\n', encoding='utf-8')
        (repo / 'b').write_text('second\n', encoding='utf-8')
        out = self.tmp / 'out'
        initial, _ = self.fixture_commit(script, str(out))
        self.assertTrue(initial.endswith('-dirty'))

        # These two different status streams became identical when NUL
        # delimiters were replaced by newlines: "?? a\n?? b\n".
        env = self.wrapped_env('go', '''\
            if [ "$1" = build ]; then
                rm -- "$EDIT_REPO/a" "$EDIT_REPO/b"
                printf x > "$COLLIDING_FILE"
            fi
            exec "$REAL_GO" "$@"
            ''', env=offline_env(**ISOLATED_GIT), REAL_GO=shutil.which('go') or 'go',
                               EDIT_REPO=str(repo), COLLIDING_FILE=str(repo / 'a\n?? b'))
        commit, stderr = self.fixture_commit(script, '--force', str(out), env=env)
        self.assertEqual(commit, 'unknown')
        self.assertIn(b'source changed during the build', stderr)

    # --- protected build/ directory -------------------------------------------------

    def test_build_directory_and_aliases_are_refused_before_creating_anything(self):
        build = ROOT / 'build'
        before = snapshot(build)
        dist_before = snapshot(ROOT / 'dist')
        build_alias = self.tmp / 'build-alias'
        build_alias.symlink_to(build)
        root_alias = self.tmp / 'root-alias'
        root_alias.symlink_to(ROOT)
        candidates = [
            str(build),
            'build',
            'build/new/nested',
            str(build / 'new' / 'nested'),
            str(ROOT / 'dist' / '..' / 'build' / 'new'),
            str(build_alias),
            str(build_alias / 'new' / 'nested'),
            str(root_alias / 'build'),
            str(root_alias / 'build' / 'new' / 'nested'),
        ]
        for candidate in candidates:
            with self.subTest(destination=candidate):
                for force in ((), ('--force',)):
                    result = self.run_script(*force, candidate)
                    self.assertEqual(result.returncode, 2, result.stderr.decode(errors='replace'))
                    self.assertEqual(snapshot(build), before)
        self.assertEqual(snapshot(ROOT / 'dist'), dist_before)
        self.assertEqual(sorted(p.name for p in self.tmp.iterdir()), ['build-alias', 'outside', 'root-alias'])

    def test_new_nested_destination_outside_build_is_created(self):
        nested = self.tmp / 'a' / 'b' / 'c'
        result = self.run_script(str(nested))
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        self.assert_complete_build(nested)

    def test_destination_paths_with_spaces_build_and_verify(self):
        out = self.tmp / 'my builds' / 'out: go1.0 x'
        result = self.run_script(str(out))
        self.assertEqual(result.returncode, 0, result.stderr.decode(errors='replace'))
        self.assert_complete_build(out)
        self.assertIn('gotoolchain: ', (out / 'BUILDINFO.txt').read_text(encoding='utf-8'))

    def test_in_repo_destinations_that_git_quotes_ignore_only_the_outputs(self):
        repo = make_fixture(self.tmp / 'repo')
        script = repo / 'scripts' / 'build.sh'
        head = subprocess.run(['git', 'rev-parse', 'HEAD'], cwd=repo, check=True, capture_output=True,
                              env={**os.environ, **ISOLATED_GIT}).stdout.decode().strip()
        for name in ('out dir', 'out-é', 'out "q"'):
            with self.subTest(name=name):
                out = repo / name   # untracked and not ignored; git status quotes its path
                commit, err = self.fixture_commit(script, str(out))
                self.assertEqual(commit, head, err.decode(errors='replace'))
                self.assertNotIn(b'source changed during the build', err)
                self.assertEqual(self.fixture_commit(script, '--force', str(out))[0], head)
                # Positive control: anything else in that directory still counts.
                (out / 'notes.txt').write_text('unrelated\n', encoding='utf-8')
                self.assertEqual(self.fixture_commit(script, '--force', str(out))[0], f'{head}-dirty')
                shutil.rmtree(out)

        # A staged rename (two paths in one status entry) counts and doesn't
        # confuse the parsing of the entries that follow it.
        fixture_git(repo, 'mv', f'cmd/{NAME}/main.go', f'cmd/{NAME}/main moved.go')
        out = repo / 'out dir'
        commit, err = self.fixture_commit(script, str(out))
        self.assertEqual(commit, f'{head}-dirty', err.decode(errors='replace'))


if __name__ == '__main__':
    unittest.main()
