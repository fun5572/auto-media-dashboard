"""Link the three Arr services via their loopback APIs without printing secrets."""
import json
import os
import secrets
import urllib.request
import xml.etree.ElementTree as ET
from pathlib import Path

from local_api import local_client

os.umask(0o077)
client = local_client()
ports = {'prowlarr': 9696, 'radarr': 7878, 'sonarr': 8989}
keys = {app: ET.parse(f'state/{app}/config.xml').findtext('ApiKey') for app in ports}
env = Path('secrets/dashboard.env')
values = dict(line.split('=', 1) for line in env.read_text().splitlines())
for app, key in keys.items():
    if not key:
        raise SystemExit(f'{app} not ready')
    values[f'HOMEPAGE_VAR_{app.upper()}_KEY'] = key
env.write_text(''.join(f'{k}={v}\n' for k, v in values.items()))


def api(app, path, obj=None, method=None):
    version = 1 if app == 'prowlarr' else 3
    url = f'http://127.0.0.1:{ports[app]}/{app}/api/v{version}/{path}'
    req = urllib.request.Request(url, json.dumps(obj).encode() if obj is not None else None,
                                 {'X-Api-Key': keys[app], 'Content-Type': 'application/json'}, method=method)
    with client.open(req, timeout=60) as res:
        return json.loads(res.read() or 'null')


def connect(app, path, name, settings):
    for current in api(app, path):
        if current['name'] != name:
            continue
        if path == 'applications' and any(f['name'] in ('baseUrl', 'prowlarrUrl')
                                          and f.get('value') != settings[f['name']] for f in current['fields']):
            for field in current['fields']:
                if field['name'] in settings:
                    field['value'] = settings[field['name']]
            api(app, f"{path}/{current['id']}", current, 'PUT')
            print(app, 'updated paths for', name)
        return
    obj = next(x for x in api(app, path + '/schema') if x['implementation'] == name)
    obj.update(name=name, enable=True)
    for field in obj['fields']:
        if field['name'] in settings:
            field['value'] = settings[field['name']]
    api(app, path, obj)
    print(app, 'connected to', name)


for app in ports:
    host = api(app, 'config/host')
    if host['authenticationMethod'] == 'none':
        pwfile = Path(f'secrets/{app}.password')
        if not pwfile.exists():
            pwfile.write_text(secrets.token_hex(24))
        pw = pwfile.read_text().strip()
        host.update(authenticationMethod='forms', authenticationRequired='enabled', username='admin',
                    password=pw, passwordConfirmation=pw, analyticsEnabled=False)
        api(app, 'config/host', host, 'PUT')
    if app == 'prowlarr':
        continue
    connect(app, 'downloadclient', 'QBittorrent',
            dict(host='qbittorrent', port=8090, username='admin', password=values['HOMEPAGE_VAR_QB_PASS']))
    connect('prowlarr', 'applications', app.capitalize(),
            dict(prowlarrUrl='http://prowlarr:9696/prowlarr', baseUrl=f'http://{app}:{ports[app]}/{app}', apiKey=keys[app]))
    root = '/library/media/' + ('Movies' if app == 'radarr' else 'TV')
    if not os.path.ismount('drive/media'):
        raise SystemExit('Google Drive mount required for library folders')
    if not any(x['path'] == root for x in api(app, 'rootfolder')):
        api(app, 'rootfolder', {'path': root})
        print(app, 'library', root)
