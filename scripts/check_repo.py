"""Repository documentation checks; no network access."""
from pathlib import Path
import re
from urllib.parse import unquote, urlsplit

REQUIRED = (
    'README.md', 'LICENSE', 'CONTRIBUTING.md', 'SECURITY.md',
    'CODE_OF_CONDUCT.md', 'CHANGELOG.md', '.gitignore', '.editorconfig',
    'docs/design.md', 'docs/diagnostics.md', 'docs/development.md',
    'docs/getting-started.md', 'docs/troubleshooting.md', 'docs/protocol.md',
    'docs/gitlab-release.md', 'docs/gitlab-renovate.md', 'docs/release.md',
    'docs/test-evidence.md', 'internal/decryptlabs/README.md',
    '.github/workflows/repository-checks.yml', '.gitlab-ci.yml',
    'scripts/check_repo.py', 'tests/test_check_repo.py',
)
MARKDOWN = tuple(path for path in REQUIRED if path.endswith('.md'))
LINK = re.compile(r'(?<!!)\[[^\]]+\]\(([^\s)]+)(?:\s+"[^"]*")?\)')


def check_repository(root: Path) -> list[str]:
    root = root.resolve()
    issues = []
    for name in REQUIRED:
        if not (root / name).is_file():
            issues.append(f'Missing required file: {name}')
    for name in MARKDOWN:
        document = root / name
        if not document.is_file():
            continue
        for target in LINK.findall(document.read_text(encoding='utf-8')):
            parsed = urlsplit(target)
            if parsed.scheme or parsed.netloc or not parsed.path:
                continue
            resolved = (document.parent / unquote(parsed.path)).resolve()
            if not resolved.is_relative_to(root) or not resolved.exists():
                issues.append(f'{name}: missing or invalid relative link: {target}')
    return issues


def main() -> int:
    root = Path(__file__).resolve().parents[1]
    problems = check_repository(root)
    for problem in problems:
        print(problem)
    if problems:
        return 1
    print('Repository documentation checks passed.')
    return 0


if __name__ == '__main__':
    raise SystemExit(main())
