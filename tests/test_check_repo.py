import importlib.util
from pathlib import Path
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('check_repo', ROOT / 'scripts' / 'check_repo.py')
assert spec is not None and spec.loader is not None
checker = importlib.util.module_from_spec(spec)
spec.loader.exec_module(checker)


class RepositoryChecks(unittest.TestCase):
    def test_missing_required_files_are_reported(self):
        with tempfile.TemporaryDirectory() as path:
            issues = checker.check_repository(Path(path))
        self.assertTrue(any('README.md' in issue for issue in issues))
        self.assertTrue(any('LICENSE' in issue for issue in issues))

    def test_repository_itself_passes(self):
        self.assertEqual(checker.check_repository(ROOT), [])

    def test_missing_relative_link_is_reported(self):
        with tempfile.TemporaryDirectory() as path:
            root = Path(path)
            for name in checker.REQUIRED:
                target = root / name
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text('ok\n', encoding='utf-8')
            (root / 'README.md').write_text('[missing](docs/missing.md)\n', encoding='utf-8')
            issues = checker.check_repository(root)
        self.assertTrue(any('docs/missing.md' in issue for issue in issues))

    def test_external_and_anchor_links_are_not_filesystem_paths(self):
        with tempfile.TemporaryDirectory() as path:
            root = Path(path)
            for name in checker.REQUIRED:
                target = root / name
                target.parent.mkdir(parents=True, exist_ok=True)
                target.write_text('ok\n', encoding='utf-8')
            (root / 'README.md').write_text('[external](https://example.com/page)\n[here](#heading)\n', encoding='utf-8')
            self.assertEqual(checker.check_repository(root), [])


if __name__ == '__main__':
    unittest.main()
