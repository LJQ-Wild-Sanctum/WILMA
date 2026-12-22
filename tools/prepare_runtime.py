"""Populate a development build from the existing 1.4.1 ZIP without running it."""
import argparse
import hashlib
from pathlib import Path
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
PACKAGE = '19269ba18b21ddfb24cf3383c222478870f12422ca55988cc34c43c3a6a37c67'
FILES = {
    'WebView2Loader.dll': '3426dcc55fdfb8b5e7ac623cf33b4ccf283fbf68a0c5a65bddfdb4d749a8abee',
    'Tutorials/custom-characters.mp4': '7ecd5ae1ae80c82483c58c0f6df7b2f858c24b23e7b6e850a262757da4382840',
    'Tutorials/custom-props.mp4': 'cc97501652c13322e96d590e19dfb92b28fb935afbe2eb5a046d02f4a6ef9960',
    'Microsoft-WebView2-SDK-LICENSE.txt': hashlib.sha256(
        (ROOT / 'assets/Microsoft-WebView2-SDK-LICENSE.txt').read_bytes()).hexdigest(),
}

def digest(file):
    with file.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()

def prepare(pkg, target, with_tutorials):
    if digest(pkg) != PACKAGE:
        raise SystemExit('Expected the complete, unchanged WILMA 1.4.1 Windows ZIP.')
    if target.is_symlink() or (target / 'Tutorials').is_symlink():
        raise SystemExit('Use a regular build directory.')
    target.mkdir(exist_ok=True)
    with zipfile.ZipFile(pkg) as source, tempfile.TemporaryDirectory(dir=target) as folder:
        pending = []
        for name, expected in FILES.items():
            if name.startswith('Tutorials/') and not with_tutorials:
                continue
            dest = target / name
            if dest.is_symlink() or (dest.exists() and (not dest.is_file() or digest(dest) != expected)):
                raise SystemExit('Existing file differs. Preserving ' + name)
            if dest.exists():
                continue
            item = Path(folder) / dest.name
            item.write_bytes(source.read(name))
            if digest(item) != expected:
                raise SystemExit('Unexpected contents for ' + name)
            pending.append((item, dest))
        for item, dest in pending:
            dest.parent.mkdir(exist_ok=True)
            with dest.open('xb') as output:
                output.write(item.read_bytes())
            print('Verified and copied', dest.name)
    print('Runtime files ready. The 1.4.1 executable was not copied.')

if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('zip', type=Path)
    parser.add_argument('--tutorials', action='store_true')
    args = parser.parse_args()
    prepare(args.zip, ROOT / 'build', args.tutorials)
