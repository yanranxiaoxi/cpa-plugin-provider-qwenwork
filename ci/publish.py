"""Publish immutable CPA packages, then attach them to the GitLab tag release."""
import hashlib
import json
import os
from pathlib import Path
import subprocess
from urllib.parse import quote
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

env = os.environ
plugin = env['PLUGIN']
version = Path('dist/version').read_text().strip()
project = f"{env['CI_API_V4_URL']}/projects/{env['CI_PROJECT_ID']}"
base = f'{project}/packages/generic/{plugin}/{version}'
tag = env.get('CI_COMMIT_TAG')


def api(url, *args, optional=False):
    # Use the same authenticated curl transport as Keycordon. Never follow
    # redirects with the job token or accept an HTML landing page as success.
    cmd = ['curl', '--silent', '--show-error', '--max-time', '300',
           '--header', 'JOB-TOKEN: ' + env['CI_JOB_TOKEN'], '--write-out',
           '\n%{http_code} %{content_type}', *args, url]
    result = subprocess.run(cmd, stdout=subprocess.PIPE)
    if result.returncode:
        raise RuntimeError(f'curl failed ({result.returncode}): {url}')
    data, _, summary = result.stdout.rpartition(b'\n')
    status, _, mime = summary.partition(b' ')
    if optional and status == b'404':
        return None
    if status not in (b'200', b'201') or mime.startswith(b'text/html'):
        raise RuntimeError(f'Unexpected GitLab response {summary!r}: {url}')
    return data


archive = Path(f'dist/{plugin}_{version}_linux_amd64.zip')
with ZipFile(archive, 'w') as z:
    for path in (Path(f'dist/{plugin}.so'), Path('LICENSE'), Path('NOTICE')):
        if path.is_file():
            z.writestr(ZipInfo(path.name), path.read_bytes(), compress_type=ZIP_DEFLATED)

checksum = hashlib.sha256(archive.read_bytes()).hexdigest()
sums = Path('dist/SHA256SUMS')
sums.write_text(f'{checksum}  {archive.name}\n')
manifest = Path('dist/install.json')
manifest.write_text(json.dumps({'version': version, 'install': {'type': 'direct', 'artifacts': [{
    'goos': 'linux', 'goarch': 'amd64', 'url': f'{base}/{archive.name}',
    'sha256': checksum, 'size': archive.stat().st_size,
}]}}, indent=2) + '\n')

links = []
for path in (archive, sums, manifest):
    url = f'{base}/{path.name}'
    existing = api(url, optional=True) if tag else None
    if existing is None:
        api(url, '--upload-file', str(path))
        existing = api(url)
    if existing != path.read_bytes():
        raise RuntimeError(f'Package content mismatch: {url}; expected {path.stat().st_size} bytes, got {len(existing or b"")}')
    links.append({'name': path.name, 'url': url, 'link_type': 'package'})
    print('Verified', url)

if tag:
    releases = f'{project}/releases'
    existing = api(f'{releases}/{quote(tag, safe="")}', optional=True)
    if existing is None:
        payload = {'name': f'{plugin} {tag}', 'tag_name': tag, 'assets': {'links': links},
                   'description': f'Linux amd64 · SHA256 `{checksum}`'}
        api(releases, '--json', json.dumps(payload))
    elif not {x['url'] for x in links} <= {x['url'] for x in json.loads(existing)['assets']['links']}:
        raise RuntimeError('Existing release does not link to these packages')
