"""One selected episode per owned qBittorrent job. Drive is the source of truth."""
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import time
import urllib.error
import urllib.parse

from drive_upload import rclone, resumable, version
from local_api import arr, local_client

STATE = Path("state/episodes/queue.json")
CATEGORY = "tv-serial"
MAX_JOBS = 4
RESERVE = 15 * 2**30
STALL = 30 * 60
METADATA_WAIT = 3 * 60
SPEED_WINDOW = 10 * 60
SLOW = 256 * 1024
TV = Path("/library/media/TV")
MOUNT = Path("drive/media")
VIDEO = {".mkv", ".mp4", ".m4v", ".avi", ".ts", ".webm"}
EPISODE = re.compile(r"(?i)(?<![a-z0-9])(?:s(\d{1,2})[ ._-]*e|(\d{1,2})x)(\d{1,3})(?!\d)")


def son(endpoint, **kwargs):
    return arr("sonarr", endpoint, **kwargs)


def qb(endpoint, **kwargs):
    from upload import qbt
    result = qbt("torrents/" + endpoint, **kwargs)
    return result if kwargs else json.loads(result)


def save(state):
    temp = STATE.with_suffix(".tmp")
    temp.write_text(json.dumps(state))
    temp.replace(STATE)


def select(job, files):
    matches = []
    for f in files:
        path = Path(f["name"])
        if (path.suffix.lower() not in VIDEO or path.is_absolute() or ".." in path.parts
                or re.search(r"(?i)(?:^|[ ./_-])(?:sample|trailer|extras?)(?:[ ./_-]|$)", str(path))):
            continue
        numbers = list(EPISODE.finditer(path.stem))
        if numbers:
            m = numbers[0]
            if (len(numbers) != 1 or int(m[1] or m[2]) != job["season"] or int(m[3]) != job["number"]
                    or re.match(r"(?i)^(?:[ ._-]*e\d| *- *\d{1,3}(?![\dp]))", path.stem[m.end():])):
                continue
        elif job["pack"]:
            continue
        matches.append(f)
    return matches[0] if len(matches) == 1 else None


def eligible(row, job, free):
    return (row.get("approved") and row.get("downloadAllowed") and (row.get("seeders") or 0) > 0
            and row["quality"]["quality"].get("resolution") == 1080
            and row.get("mappedSeriesId") == job["series"] and row.get("mappedSeasonNumber") == job["season"]
            and (row.get("fullSeason") or (row.get("mappedEpisodeNumbers") == [job["number"]]
                 and 0 < row["size"] <= free - RESERVE)))


def magnet(row):
    # Only resolve the local Prowlarr download endpoint. Never follow a remote redirect.
    link = row.get("magnetUrl")
    if not link:
        url = urllib.parse.urlsplit(row.get("downloadUrl") or "")
        if (url.scheme != "http" or url.netloc != "prowlarr:9696"
                or not re.fullmatch(r"/prowlarr/\d+/download", url.path)):
            return None
        try:
            with local_client().open(url._replace(netloc="127.0.0.1:9696").geturl(), timeout=25):
                return None
        except urllib.error.HTTPError as e:
            if e.code not in (301, 302, 303, 307, 308):
                raise
            link = e.headers.get("Location", "")
    url = urllib.parse.urlsplit(link)
    if url.scheme != "magnet" or "\n" in link or "\r" in link:
        return None
    fields = urllib.parse.parse_qs(url.query)
    for xt in fields.get("xt", []):
        if re.fullmatch(r"(?i)urn:btih:[a-f0-9]{40}", xt):
            args = {"xt": xt, "tr": fields.get("tr", [])}
            return xt[-40:].lower(), "magnet:?" + urllib.parse.urlencode(args, doseq=True)


def playable(path):
    result = subprocess.run(["bin/ffprobe", "-v", "error", "-protocol_whitelist", "file",
                             "-show_entries", "stream=codec_type", "-of", "json", str(path)],
                            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, timeout=60)
    if result.returncode:
        return False
    return {"audio", "video"} <= {s.get("codec_type") for s in json.loads(result.stdout).get("streams", [])}


def verify(path, remote, log):
    before = version(path)
    checkpoint = resumable(path, remote, before, log)
    meta = json.loads(rclone("lsjson", "--stat", "--hash", remote))
    with path.open("rb") as stream:
        digest = hashlib.file_digest(stream, "md5").hexdigest()
    if meta["Size"] != before[1] or meta["Hashes"]["md5"] != digest or version(path) != before:
        raise ValueError("remote verification failed")
    checkpoint.unlink(missing_ok=True)
    print("Upload finished successfully: verified episode", file=log, flush=True)
    return before


def claimed(state):
    return {item["hash"] for job in state["jobs"].values()
            for item in (job, job.get("probe")) if item}


def start(state, torrents, free, now):
    if (len(state["jobs"]) >= MAX_JOBS or now < state.get("next", 0)
            or free <= RESERVE or son("queue")["totalRecords"]):
        return
    busy = claimed(state)
    if any(t["category"] == CATEGORY and k not in busy
           and not t["state"].startswith("stopped") for k, t in torrents.items()):
        return
    shows = {s["id"]: s for s in son("series") if s["monitored"] and Path(s["path"]).parent == TV}
    missing = son("wanted/missing?monitored=true&pageSize=1000&sortKey=airDateUtc&sortDirection=ascending")
    episode = next((e for e in missing["records"] if e["seriesId"] in shows and e["seasonNumber"] > 0
                    and e["monitored"] and not e["hasFile"] and str(e["id"]) not in state["jobs"]
                    and state["wait"].get(str(e["id"]), 0) <= now), None)
    if not episode:
        state["next"] = now + 300
        return
    sid, season, number = episode["seriesId"], episode["seasonNumber"], episode["episodeNumber"]
    job = dict(series=sid, season=season, number=number, episode=episode["id"],
               folder=Path(shows[sid]["path"]).name)
    print("Searching", sid, season, number)
    if request_source(state, job, torrents, free, now):
        return
    state["wait"].setdefault(str(episode["id"]), now + 6 * 3600)
    state["next"] = now + 90
    print("No eligible candidate", episode["id"])


def rank(row):
    # Seed counts are estimates. At equal availability prefer fewer bytes.
    return row["fullSeason"], -row["seeders"] / max(row["size"], 2**30), row["size"]


def request_source(state, job, torrents, free, now):
    probing = "hash" in job
    sid, season, number = job["series"], job["season"], job["number"]
    queries = [f"episodeId={job['episode']}"]
    if not probing:
        queries.append(f"seriesId={sid}&seasonNumber={season}")
    busy = claimed(state)
    for query in queries:
        rows = son("release?" + query, timeout=150)
        candidates = [r for r in rows if eligible(r, job, free)]
        candidates.sort(key=rank)
        for row in candidates:
            if probing and row["seeders"] <= torrents[job["hash"]]["num_seeds"]:
                continue
            try:
                result = magnet(row)
            except OSError:
                continue
            if not result:
                continue
            key, link = result
            if key in busy and row["fullSeason"] and not probing:
                # One qBittorrent job cannot select two episodes from the same pack.
                state["wait"][str(job["episode"])] = now + 180
                continue
            if key in busy or key in torrents or state["skip"].get(key, 0) > now:
                continue
            quality = row["quality"]["quality"]["name"]
            if not re.fullmatch(r"[\w .-]+", quality):
                continue
            candidate = {k: job[k] for k in ("series", "season", "number", "episode", "folder")}
            candidate.update(hash=key, pack=row["fullSeason"], quality=quality, updated=int(time.time()))
            if probing:
                job["probe"] = candidate
            else:
                state["jobs"][str(job["episode"])] = candidate
            save(state)
            qb("add", urls=link, category=CATEGORY, savepath=directory(key), autoTMM="false",
               stopCondition="MetadataReceived", stopped="false")
            print("Requested metadata", sid, season, number, quality, "pack", candidate["pack"])
            return True
    return False


def directory(key):
    if not re.fullmatch("[0-9a-f]{40}", key):
        raise ValueError("invalid torrent id")
    return f"/downloads/{CATEGORY}/{key}"


def owned(torrent, key):
    return (torrent["category"] == CATEGORY and torrent["hash"] == key
            and torrent["save_path"].rstrip("/") == directory(key))


def stop(key):
    qb("stop", hashes=key)
    for _ in range(12):
        time.sleep(.5)
        current = qb("info?hashes=" + key)
        if len(current) == 1 and owned(current[0], key) and current[0]["state"].startswith("stopped"):
            return
    raise RuntimeError("waiting for stop")


def retry(state, job, now, reason):
    key = job["hash"]
    stop(key)
    state["skip"][key] = now + 24 * 3600
    # Retain partial payloads until a replacement is verified.
    state["held"].setdefault(str(job["episode"]), []).append(key)
    del state["jobs"][str(job["episode"])]
    print("Switching source", job["episode"], reason)


def complete(state, job, video, now):
    key = job["hash"]
    path = Path("downloads/qb", CATEGORY, key, video["name"]).absolute()
    if path.resolve() != path or not path.is_file() or path.stat().st_size != video["size"]:
        raise ValueError("unsafe or incomplete episode file")
    if "verified" not in job and not playable(path):
        retry(state, job, now, "missing video or audio")
        return
    show = son(f"series/{job['series']}")
    season, number = job["season"], job["number"]
    folder = job["folder"]
    if Path(show["path"]) != TV / folder or folder in ("", ".", "..") or "/" in folder:
        raise ValueError("series moved")
    dest = Path("TV", folder)
    if show["seasonFolder"]:
        dest /= f"Season {season:02d}"
    dest /= f"{folder} - S{season:02d}E{number:02d} [{job['quality']}]{path.suffix.lower()}"
    episode = son(f"episode/{job['episode']}")
    if (episode["seriesId"], episode["seasonNumber"], episode["episodeNumber"]) != (job["series"], season, number):
        raise ValueError("episode metadata changed")
    if episode["hasFile"] and son(f"episodefile/{episode['episodeFileId']}")["path"] != "/library/media/" + str(dest):
        raise ValueError("another file was imported")
    if "verified" not in job or episode["hasFile"]:
        if "verified" in job and list(version(path)) != job["verified"]:
            raise ValueError("episode changed after upload")
        with open("logs/episodes.log", "w") as log:
            before = verify(path, "gdrive:AutoMedia/" + str(dest), log)
        job["verified"] = list(before)
        save(state)
        print("Drive verified", job["episode"])
    if not episode["hasFile"]:
        if (MOUNT / dest).is_file() and now >= job.get("scan", 0):
            son("command", post=dict(name="RescanSeries", seriesId=job["series"]))
            job["scan"] = now + 120
            print("Requested Sonarr rescan", job["episode"])
        return
    # Never delete by category or name. Recheck the exact owned download after upload.
    for owner in state["held"].get(str(job["episode"]), []) + [key]:
        current = qb("info?hashes=" + owner)
        if not current and owner != key:
            continue
        if len(current) != 1 or not owned(current[0], owner) or not current[0]["state"].startswith("stopped"):
            raise ValueError("download ownership or status changed")
        if list(version(path)) != job["verified"]:
            raise ValueError("episode changed")
        qb("delete", hashes=owner, deleteFiles="true")
    state["cleanup"] = {"hash": key, "path": str(path)}
    state["held"].pop(str(job["episode"]), None)
    del state["jobs"][str(job["episode"])]
    print("Sonarr imported, requested local cleanup", job["episode"])


def slow(torrent):
    return (torrent["state"] in ("downloading", "stalledDL")
            and torrent["progress"] < .5 and torrent["dlspeed"] < SLOW)


def check_probe(state, job, torrents, free, now):
    # Only the metadata is fetched alongside the original download.
    probe = job["probe"]
    key = probe["hash"]
    other = torrents.get(key)
    if other and not owned(other, key):
        raise ValueError("unmanaged probe")
    original = torrents.get(job["hash"])
    if original and slow(original) and free > RESERVE:
        if other and other["state"].startswith("stopped") and other["total_size"] > 0:
            video = select(probe, qb("files?hash=" + key))
            if video and video["size"] <= free - RESERVE:
                retry(state, job, now, "sustained low throughput")
                probe["switched"] = True
                state["jobs"][str(job["episode"])] = probe
                return
        elif now - probe["updated"] < METADATA_WAIT:
            return
    if other:
        if not other["state"].startswith("stopped"):
            stop(key)
        state["held"].setdefault(str(job["episode"]), []).append(key)
    state["skip"][key] = now + 24 * 3600
    del job["probe"]


def tick(state, torrents, free, now):
    # qBittorrent acknowledges deletion before the files disappear.
    cleanup = state.get("cleanup")
    if cleanup:
        if cleanup["hash"] in torrents or Path(cleanup["path"]).exists():
            print("Waiting for local cleanup")
            return
        del state["cleanup"]
        print("Local cleanup confirmed")
    jobs = state.setdefault("jobs", {})
    if "active" in state:  # Adopt the original single download in place.
        old = state.pop("active")
        jobs[str(old["episode"])] = old

    # Reserve remaining bytes for running downloads, including manual tasks.
    pending = sum(max(0, t["amount_left"]) for t in torrents.values()
                  if not t["state"].startswith("stopped"))
    finished = []
    for job in list(jobs.values()):
        pending += advance(state, job, torrents, free, free - pending, now, finished) or 0
    if finished:
        # Serialize writes to the Drive progress log. Rotate while waiting for a rescan.
        job, video = finished[0]
        key = str(job["episode"])
        jobs[key] = jobs.pop(key)
        save(state)
        complete(state, job, video, now)
    elif len(jobs) < MAX_JOBS:
        start(state, torrents, free - pending, now)


def advance(state, job, torrents, free, available, now, finished):
    """Check one download and return newly committed bytes for this pass."""
    key = job["hash"]
    torrent = torrents.get(key)
    if torrent and not owned(torrent, key):
        raise ValueError("unmanaged torrent")
    if "probe" in job:
        released = max(0, torrent["amount_left"]) if torrent else 0
        check_probe(state, job, torrents, available + released, now)
        if state["jobs"].get(str(job["episode"])) is not job or "probe" in job:
            return
    if not torrent:
        if now - job["updated"] > 180 and "verified" not in job:
            state["wait"][str(job["episode"])] = now + 3600
            del state["jobs"][str(job["episode"])]
        elif "verified" in job and son(f"episode/{job['episode']}")["hasFile"]:
            state["held"].pop(str(job["episode"]), None)
            del state["jobs"][str(job["episode"])]
        return
    stopped = torrent["state"].startswith("stopped")
    if torrent["state"] == "metaDL" or not torrent["total_size"]:
        if now - job["updated"] > METADATA_WAIT:
            retry(state, job, now, "metadata timeout")
        return
    files = qb("files?hash=" + key)
    if not files:
        return
    video = select(job, files)
    if not video:
        retry(state, job, now, "no unambiguous episode")
        return
    target = video["index"]
    if "index" not in job:
        if not stopped:
            stop(key)
        if video["size"] > free - RESERVE:
            retry(state, job, now, "too large")
            return
        others = [str(f["index"]) for f in files if f["index"] != target and f["priority"]]
        if others:
            qb("filePrio", hash=key, id="|".join(others), priority=0)
        job.update(index=target, updated=now, ready=True)
        save(state)
        files = qb("files?hash=" + key)
    if job["index"] != target or [f["index"] for f in files if f["priority"]] != [target]:
        stop(key)
        raise ValueError("unexpected file selection")
    if video["progress"] == 1 and torrent["amount_left"] == 0:
        if not stopped:
            stop(key)
        finished.append((job, video))
        return
    monitor = (not job.get("switched") and free > RESERVE
               and torrent["state"] in ("downloading", "stalledDL"))
    if not monitor:
        job.pop("sample", None)
    if free < RESERVE:
        if not stopped:
            stop(key)
            job["ready"] = True
        print("Paused for disk space")
        return
    if job.get("ready"):
        remaining = video["size"] * (1 - video["progress"])
        if available - RESERVE < remaining:
            return
        qb("start", hashes=key)
        job.update(ready=False, updated=now)
        print("Downloading", job["series"], job["season"], job["number"], video["size"])
        return remaining
    if stopped:  # Respect a manual pause.
        job["updated"] = now
        return
    if torrent["completed"] > job.get("bytes", 0):
        job.update(bytes=torrent["completed"], updated=now)
    elif now - job["updated"] > STALL:
        retry(state, job, now, "no progress")
        return
    if monitor:
        since, done = job.setdefault("sample", [now, torrent["completed"]])
        if now - since >= SPEED_WINDOW:
            job["sample"] = [now, torrent["completed"]]
            if slow(torrent) and torrent["completed"] - done < SLOW * (now - since):
                request_source(state, job, torrents, available, now)


def main():
    from upload import config, qbt
    if not os.path.ismount(MOUNT):
        raise RuntimeError("Drive not mounted")
    qbt("auth/login", username=config["HOMEPAGE_VAR_QB_USER"], password=config["HOMEPAGE_VAR_QB_PASS"])
    now = int(time.time())
    state = json.loads(STATE.read_text()) if STATE.exists() else {"held": {}, "skip": {}, "wait": {}}
    for name in ("wait", "skip"):
        state[name] = {k: v for k, v in state[name].items() if v > now}
    torrents = {t["hash"]: t for t in qb("info")}
    tick(state, torrents, shutil.disk_usage("downloads/qb").free, now)
    save(state)


if __name__ == "__main__":
    try:
        main()
    except Exception as e:
        # No signed URLs, file names, credentials or Drive session addresses in journal.
        import traceback
        frame = next(f for f in reversed(traceback.extract_tb(e.__traceback__)) if f.filename == __file__)
        print("Episode queue retry", type(e).__name__, Path(frame.filename).name, frame.lineno,
              getattr(e, "code", ""))
        raise SystemExit(1)
