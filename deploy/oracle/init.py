"""Create credentials on the deployment host. Never overwrite an existing password."""
import base64
import hashlib
import os
import secrets
from pathlib import Path

os.umask(0o077)
for folder in ("secrets", "logs", "state/dashboard", "state/traffic", "state/aria2", "state/qb/qBittorrent",
               "state/prowlarr", "state/radarr", "state/sonarr", "drive/media",
               "downloads/qb", "downloads/aria2/tv", "downloads/aria2/adult"):
    Path(folder).mkdir(exist_ok=True, parents=True)
Path("state/aria2/session").touch()
if not Path(".env").exists():
    Path(".env").write_text(f"MEDIA_UID={os.getuid()}\nMEDIA_GID={os.getgid()}\n")
login = Path("secrets/media.password")
if not login.exists():
    login.write_text(secrets.token_urlsafe(24))
env = Path("secrets/dashboard.env")
if not env.exists():
    passwd = secrets.token_hex(24)
    token = secrets.token_hex(32)
    env.write_text(f"HOMEPAGE_VAR_QB_USER=admin\nHOMEPAGE_VAR_QB_PASS={passwd}\nHOMEPAGE_VAR_ARIA2_SECRET={token}\n")
values = dict(line.split("=", 1) for line in env.read_text().splitlines())
qb = Path("state/qb/qBittorrent/qBittorrent.conf")
if not qb.exists():
    salt = os.urandom(16)
    digest = hashlib.pbkdf2_hmac("sha512", values["HOMEPAGE_VAR_QB_PASS"].encode(), salt, 100000)
    auth = ":".join(base64.b64encode(s).decode() for s in (salt, digest))
    qb.write_text(fr"""[LegalNotice]
Accepted=true

[BitTorrent]
Session\DefaultSavePath=/downloads
Session\GlobalMaxSeedingMinutes=1
Session\IgnoreSlowTorrentsForQueueing=true
Session\MaxActiveDownloads=6
Session\MaxActiveTorrents=12
Session\MaxConnections=150
Session\GlobalUPSpeedLimit=256
Session\QueueingSystemEnabled=true

[Preferences]
WebUI\Port=8090
WebUI\Password_PBKDF2="@ByteArray({auth})"
WebUI\Username=admin
WebUI\ServerDomains="qbittorrent;localhost;127.0.0.1"
""")
aria = Path("secrets/aria2.conf")
if not aria.exists():
    aria.write_text(f"""enable-rpc=true
rpc-listen-all=true
rpc-secret={values['HOMEPAGE_VAR_ARIA2_SECRET']}
dir=/opt/aria2/downloads
input-file=/state/session
save-session=/state/session
save-session-interval=30
max-concurrent-downloads=2
max-overall-upload-limit=256K
seed-time=0
enable-dht=false
enable-dht6=false
enable-peer-exchange=false
allow-overwrite=false
check-certificate=true
""")
