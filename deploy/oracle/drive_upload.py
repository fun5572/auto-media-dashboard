"""Persist Drive resumable sessions for large manual uploads. Never log session URLs."""
import configparser
import hashlib
import http.client
import json
import mimetypes
import os
from pathlib import Path
import random
import re
import subprocess
import time
from urllib.parse import urlsplit


CHUNK = 64 * 1024 * 1024
SESSIONS = Path("secrets/drive-uploads")


def version(path):
    st = path.stat()
    return st.st_ino, st.st_size, st.st_mtime_ns


def rclone(*args):
    return subprocess.check_output(["bin/rclone", *args, "--retries=1", "--low-level-retries=3"],
                                   stderr=subprocess.DEVNULL, timeout=90)


def authorization():
    # The preceding rclone directory lookup refreshes the access token if needed.
    config = configparser.RawConfigParser()
    config.read(os.environ["RCLONE_CONFIG"])
    return "Bearer " + json.loads(config["gdrive"]["token"])["access_token"]


def start_session(folder, name, size, mime):
    parent, leaf = folder.rsplit("/", 1)
    rows = json.loads(rclone("lsjson", "--dirs-only", parent))
    folder_id, = [row["ID"] for row in rows if row["Name"] == leaf]
    headers = {"Authorization": authorization(), "Content-Type": "application/json; charset=UTF-8",
               "X-Upload-Content-Type": mime, "X-Upload-Content-Length": str(size)}
    body = json.dumps({"name": name, "parents": [folder_id], "mimeType": mime}).encode()
    conn = http.client.HTTPSConnection("www.googleapis.com", timeout=60)
    try:
        conn.request("POST", "/upload/drive/v3/files?uploadType=resumable&fields=id,size,md5Checksum",
                     body, headers)
        response = conn.getresponse()
        location = response.getheader("Location")
        if response.status != 200 or not location:
            print("Drive session start HTTP", response.status, flush=True)
            if response.status == 429:
                delay = response.getheader("Retry-After", "")
                time.sleep(max(60, int(delay) if delay.isdecimal() else 0) + random.random())
            raise RuntimeError(f"Drive session start HTTP {response.status}")
        return location
    finally:
        conn.close()


def progress(out, name, offset, size, speed):
    # Keep the dashboard's existing rclone log parser, using only confirmed bytes.
    name = " ".join(name.splitlines())
    eta = f"{int((size - offset) / speed)}s" if speed else "-"
    print(f"Transferring:\n * {name}: {100 * offset / size:.2f}% / {size / 2**30:.4f} GiB, "
          f"{speed / 2**20:.3f} MiB/s, {eta}\n", file=out, flush=True)


def transfer(path, before, mime, checkpoint, out):
    url = urlsplit(checkpoint.read_text())
    if (url.scheme != "https" or url.netloc not in ("www.googleapis.com", "content.googleapis.com",
                                                   "drive.googleapis.com")
            or not url.path.startswith("/upload/drive/")):
        raise ValueError("unexpected session host or path")
    conn = http.client.HTTPSConnection(url.hostname, timeout=150)
    headers = {"Authorization": authorization(), "Content-Type": mime}
    size = before[1]
    offset = failures = 0
    probe = True
    try:
        with path.open("rb") as src:
            while True:
                if version(path) != before:
                    raise ValueError("source changed")
                if probe:
                    data = b""
                    headers["Content-Range"] = f"bytes */{size}"
                else:
                    src.seek(offset)
                    data = src.read(CHUNK)
                    if not data:
                        raise ValueError("unexpected end of file")
                    headers["Content-Range"] = f"bytes {offset}-{offset + len(data) - 1}/{size}"
                started = time.monotonic()
                try:
                    conn.request("PUT", url.path + "?" + url.query, data, headers)
                    response = conn.getresponse()
                    body = response.read()
                    status = response.status
                    delay = response.getheader("Retry-After", "")
                except (OSError, http.client.HTTPException):
                    status, delay, body = 503, "", b""
                if status in (200, 201):
                    # Caller verifies the object by path, size and MD5 before cleanup.
                    return
                if status == 308:
                    received = response.getheader("Range")
                    ack = int(re.fullmatch(r"bytes=0-(\d+)", received)[1]) + 1 if received else 0
                    if not offset <= ack < size or (not probe and ack > offset + len(data)):
                        raise ValueError("invalid server offset")
                    if ack > offset:
                        failures = 0
                    if probe or ack > offset:
                        speed = 0 if probe else (ack - offset) / max(.001, time.monotonic() - started)
                        progress(out, path.name, ack, size, speed)
                        offset, probe = ack, False
                        continue
                if status in (404, 410):
                    checkpoint.unlink()
                    print("Drive session expired, check remote before restarting", file=out)
                    raise RuntimeError("session expired")
                if status == 401 and failures == 0:
                    rclone("lsjson", "--stat", "gdrive:AutoMedia")
                    headers["Authorization"] = authorization()
                elif not (status in (308, 408, 429) or 500 <= status < 600 or
                          (status == 403 and b"ratelimitexceeded" in body.lower())):
                    print("Drive upload HTTP", status, file=out)
                    raise RuntimeError("upload rejected")
                conn.close()
                probe = True
                failures += 1
                wait = max(int(delay) if delay.isdecimal() else 0, min(900, 15 * 2**(failures - 1)))
                progress(out, path.name, offset, size, 0)
                print("Drive HTTP", status, "confirmed bytes", offset, "backoff seconds", wait, file=out, flush=True)
                print("Drive HTTP", status, "backoff seconds", wait, flush=True)
                time.sleep(wait + random.random())
                if failures >= 6:
                    raise RuntimeError("retry later with saved session")
    finally:
        conn.close()


def resumable(path, remote, before, out):
    folder, name = remote.rsplit("/", 1)
    SESSIONS.mkdir(mode=0o700, parents=True, exist_ok=True)
    key = hashlib.sha256(json.dumps([remote, before]).encode()).hexdigest()
    checkpoint = SESSIONS / (key + ".session")
    rclone("mkdir", folder)
    existing = [r for r in json.loads(rclone("lsjson", folder)) if r["Name"] == name]
    if existing:
        if len(existing) != 1 or existing[0]["Size"] != before[1] or existing[0]["IsDir"]:
            raise ValueError("conflicting Drive object")
        # A lost final response may leave a complete object. Verify it without reuploading.
        return checkpoint
    mime = mimetypes.guess_type(name)[0] or "application/octet-stream"
    if not checkpoint.exists():
        url = start_session(folder, name, before[1], mime)
        tmp = checkpoint.with_suffix(".tmp")
        with tmp.open("w") as stream:
            stream.write(url)
            stream.flush()
            os.fsync(stream.fileno())
        tmp.replace(checkpoint)
    transfer(path, before, mime, checkpoint, out)
    return checkpoint
