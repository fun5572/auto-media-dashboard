"""Upload completed manual jobs. Radarr and Sonarr import their own categories."""
import hashlib
import http.cookiejar
import json
import os
from pathlib import Path
import subprocess
import time
import urllib.parse
import urllib.request

from drive_upload import CHUNK, resumable, version
from local_api import local_client
from manual_library import record_verified

os.umask(0o077)
os.environ["RCLONE_CONFIG"] = str(Path("secrets/rclone.conf").absolute())
config = dict(line.split("=", 1) for line in Path("secrets/dashboard.env").read_text().splitlines())
rpc_client = local_client()
qb = local_client(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
base = "http://127.0.0.1:8090"


def qbt(path, **fields):
    data = urllib.parse.urlencode(fields).encode() if fields else None
    req = urllib.request.Request(base + "/api/v2/" + path, data, {"Referer": base})
    with qb.open(req, timeout=15) as response:
        return response.read()


def aria(method, *args):
    rpc = {"jsonrpc": "2.0", "id": "upload", "method": "aria2." + method,
           "params": ["token:" + config["HOMEPAGE_VAR_ARIA2_SECRET"], *args]}
    req = urllib.request.Request("http://127.0.0.1:6800/jsonrpc", json.dumps(rpc).encode(),
                                 {"Content-Type": "application/json"})
    with rpc_client.open(req, timeout=15) as response:
        return json.load(response)["result"]


def pending_qb():
    qbt("auth/login", username=config["HOMEPAGE_VAR_QB_USER"], password=config["HOMEPAGE_VAR_QB_PASS"])
    categories = {"": "Movies", "manual-movie": "Movies", "manual-tv": "TV", "adult": "Private/JAV"}
    for item in json.loads(qbt("torrents/info?filter=completed")):
        dest = categories.get(item["category"])
        # A stalled seed can remain active even after the configured seeding limit.
        if item["state"] in ("uploading", "stalledUP", "queuedUP") and time.time() - item["completion_on"] >= 60:
            if dest or item["category"] in ("radarr", "tv-sonarr"):
                qbt("torrents/stop", hashes=item["hash"])
            continue
        if not dest or item["state"] not in ("stoppedUP", "pausedUP"):
            continue
        saved = Path(item["save_path"])
        if saved.is_relative_to("/opt/qbittorrent/downloads"):
            saved = Path("/downloads") / saved.relative_to("/opt/qbittorrent/downloads")
        saved = saved.relative_to("/downloads")
        files = json.loads(qbt("torrents/files?hash=" + item["hash"]))
        paths = [(saved / f["name"], Path(f["name"])) for f in files if f["priority"] and f["progress"] == 1]
        yield item["hash"], dest, paths


def pending_aria():
    for item in aria("tellStopped", 0, 1000, ["gid", "status", "dir", "files", "followedBy"]):
        if item["status"] != "complete" or item.get("followedBy"):
            continue
        root = Path("/opt/aria2/downloads")
        folder = Path(item["dir"]).relative_to(root)
        dest = {"tv": "TV", "adult": "Private/JAV"}.get(str(folder), "Movies")
        paths = [Path(f["path"]) for f in item["files"] if f["selected"] == "true"]
        yield item["gid"], dest, [(p.relative_to(root), p.relative_to(item["dir"])) for p in paths]


def upload(source, job, dest, paths):
    if not paths:
        return
    root = Path("downloads", source).absolute()
    log = source + ("-upload-adult.log" if dest.startswith("Private/") else "-upload.log")
    verified = {}
    with open(Path("logs", log), "w") as out:
        for local, name in paths:
            path = root / local
            if (local.is_absolute() or name.is_absolute() or ".." in local.parts + name.parts
                    or path.resolve() != path or not path.is_file()):
                raise ValueError("invalid download path")
            remote = f"gdrive:AutoMedia/{dest}/{name}"
            before = version(path)
            checkpoint = None
            if before[1] >= CHUNK:
                checkpoint = resumable(path, remote, before, out)
            else:
                subprocess.run(["bin/rclone", "copyto", str(path), remote, "--checksum", "--immutable",
                                "--stats=5s", "--log-level=INFO"], check=True, stdout=out, stderr=out)
            meta = json.loads(subprocess.check_output(["bin/rclone", "lsjson", "--stat", "--hash",
                                                       "--log-level=ERROR", remote]))
            with path.open("rb") as stream:
                digest = hashlib.file_digest(stream, "md5").hexdigest()
            if meta["Size"] != before[1] or meta["Hashes"]["md5"] != digest or version(path) != before:
                raise ValueError("remote verification failed")
            if checkpoint:
                checkpoint.unlink(missing_ok=True)
            verified[path] = before
        record_verified(dest, [(name, verified[root / local][1]) for local, name in paths])
        if source == "qb":
            qbt("torrents/delete", hashes=job, deleteFiles="false")
        else:
            aria("removeDownloadResult", job)
        for path, before in verified.items():
            if version(path) == before:
                path.unlink()
        print("Upload finished successfully:", job, file=out)


if __name__ == "__main__":
    failed = False
    for source, pending in (("qb", pending_qb), ("aria2", pending_aria)):
        try:
            for job, dest, paths in pending():
                try:
                    upload(source, job, dest, paths)
                except Exception as exc:
                    failed = True
                    print(source, job, type(exc).__name__, "check private upload log")
        except Exception as exc:
            failed = True
            print(source, type(exc).__name__, "could not read queue")
    raise SystemExit(int(failed))
