"""Publish immutable CPA packages, then attach them to the GitLab tag release."""
import hashlib
import json
import os
from pathlib import Path
from urllib.error import HTTPError
from urllib.parse import quote
from urllib.request import ProxyHandler, Request, build_opener
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo

env = os.environ
# Keep GitLab job authentication on the direct origin connection.
client = build_opener(ProxyHandler({}))
plugin = env['PLUGIN']
version = Path('dist/version').read_text().strip()
project = f"{env['CI_API_V4_URL']}/projects/{env['CI_PROJECT_ID']}"
base = f'{project}/packages/generic/{plugin}/{version}'
tag = env.get('CI_COMMIT_TAG')


def api(url, method='GET', body=None):
    req = Request(url, method=method, data=body)
    req.add_unredirected_header('JOB-TOKEN', env['CI_JOB_TOKEN'])
    req.add_header('User-Agent', 'GitLab-Runner/CPA-Publisher')
    if body is not None:
        req.add_header('Content-Type', 'application/json' if method == 'POST' else 'application/octet-stream')
    try:
        with client.open(req, timeout=300) as res:
            print(method, res.status, res.headers.get('Content-Type'), res.headers.get('Content-Length'))
            if res.headers.get_content_type() == 'text/html':
                raise RuntimeError('Expected GitLab API data, received HTML')
            return res.read()
    except HTTPError as err:
        if method == 'GET' and err.code == 404:
            return None
        raise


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
    existing = api(url)
    if existing is None:
        api(url, 'PUT', path.read_bytes())
        existing = api(url)
    if existing != path.read_bytes():
        raise RuntimeError(f'Package content mismatch: {url}; expected {path.stat().st_size} bytes, got {len(existing or b"")}')
    links.append({'name': path.name, 'url': url, 'link_type': 'package'})
    print('Verified', url)

if tag:
    releases = f'{project}/releases'
    existing = api(f'{releases}/{quote(tag, safe="")}')
    if existing is None:
        payload = {'name': f'{plugin} {tag}', 'tag_name': tag, 'assets': {'links': links},
                   'description': f'Linux amd64 · SHA256 `{checksum}`'}
        api(releases, 'POST', json.dumps(payload).encode())
    elif not {x['url'] for x in links} <= {x['url'] for x in json.loads(existing)['assets']['links']}:
        raise RuntimeError('Existing release does not link to these packages')
