"""Check tracked paths and common credential markers without printing values."""
from pathlib import Path
import re
import subprocess

root = Path(__file__).resolve().parents[1]
paths = subprocess.check_output(['git', 'ls-files', '-z'], cwd=root).split(b'\0')
blocked_roots = {'data', 'private', 'backups', 'downloads', 'profile', '.venv', 'staticfiles', 'node_modules'}
markers = {
    'GitHub token': re.compile(r'\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{40,})\b'),
    'AWS access key': re.compile(r'\b(?:AKIA|ASIA)[A-Z0-9]{16}\b'),
    'OpenAI-style secret': re.compile(r'\bsk-(?:proj-|svcacct-)?[A-Za-z0-9_-]{32,}\b'),
    'private key': re.compile(r'-----BEGIN (?:RSA |EC |OPENSSH )?PRIVATE KEY-----'),
}
problems = []
count = 0
for raw in paths:
    if not raw:
        continue
    name = raw.decode()
    relative = Path(name)
    path = root / relative
    count += 1
    if relative.parts[0] in blocked_roots:
        problems.append((name, 'runtime/private directory'))
    if (relative.name.lower().startswith('.env') or relative.suffix.lower() in {'.env', '.sqlite3', '.dump', '.key', '.pem', '.p12', '.pfx', '.bundle'}):
        problems.append((name, 'private file or Git archive'))
    if path.is_symlink():
        problems.append((name, 'symlink requires explicit review'))
        continue
    try:
        text = path.read_text(encoding='utf-8')
    except UnicodeDecodeError:
        continue
    for label, pattern in markers.items():
        if pattern.search(text):
            problems.append((name, label))
if problems:
    for name, reason in problems:
        print(f'BLOCKED: {name}: {reason}')
    raise SystemExit(1)
print(f'PASS: {count} tracked files checked for excluded paths and common credential markers.')
print('This check is not a comprehensive secret or application-security audit.')
