"""Release metadata guard. Does not publish or install the application."""
import json
from pathlib import Path
import re

root = Path(__file__).resolve().parents[1]
source = (root / 'sanctum_download.go').read_text()
version = re.search(r'const wilmaVersion\s*=\s*"([^"]+)"', source)[1]
assert version == '2.0.0', 'Unexpected release runtime version'
version = version.split('-')[0]
resources = json.loads((root / 'winres.json').read_text())['RT_VERSION']['#1']['0000']
assert resources['fixed']['file_version'] == version + '.0', 'FileVersion disagrees with runtime'
assert resources['fixed']['product_version'] == version + '.0', 'ProductVersion disagrees with runtime'
assert resources['info']['0409']['ProductVersion'] == version, 'Product metadata disagrees with runtime'
assert f'version="{version}.0"' in (root / 'assets/studio.manifest').read_text(), 'Windows manifest disagrees'
html = (root / 'web/index.html').read_text()
assert html.count('<small data-wilma-version>{{WILMA_VERSION}}</small>') == 1, 'Sidebar must use runtime version template'
server = (root / 'server.go').read_text()
assert 'strings.ReplaceAll(string(b), "{{WILMA_VERSION}}", wilmaVersion)' in server, 'Runtime sidebar rendering missing'
assert 'TestServedSidebarAndStatusUseSameRuntimeVersion' in (root / 'stabilization_test.go').read_text(), 'Runtime HTTP version regression missing'
print('PASS: runtime version drives sidebar and agrees with Windows metadata:', version)
