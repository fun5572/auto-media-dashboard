"""Find time-aligned Chinese sidecars for the regular Drive library."""
import bisect
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import time
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET

from local_api import local_client

MEDIA = Path("drive/media")
STATE = Path("state/subtitles/retry.json")
CHINESE = re.compile(r"(?<![a-z])(?:zh(?:cn|tw|hk)?|zho|chi|chs|cht|cmn|chinese|mandarin|hans|hant)(?![a-z])"
                     r"|中文|简体|繁体|簡體|繁體", re.I)
TIMESTAMP = r"(\d{2}):([0-5]\d):([0-5]\d)[,.](\d{3})"
CUE = re.compile(r"\d+\s*\n" + TIMESTAMP + r"\s*-->\s*" + TIMESTAMP + r"[ \t]*\n(.+)", re.S)
WINDOWS = (.12, .34, .58, .80)
client = local_client()


def has_sidecar(video):
    prefix = video.stem.casefold() + "."
    for path in video.parent.iterdir():
        name = path.name.casefold()
        if name.startswith(prefix) and path.suffix.lower() in (".srt", ".ass", ".ssa", ".vtt", ".sub", ".sup", ".idx"):
            if CHINESE.search(name[len(prefix):]):
                return True
    return False


def arr(service, endpoint):
    port = 7878 if service == "radarr" else 8989
    key = ET.parse(f"state/{service}/config.xml").findtext("ApiKey")
    req = urllib.request.Request(f"http://127.0.0.1:{port}/api/v3/{endpoint}", headers={"X-Api-Key": key})
    with client.open(req, timeout=20) as response:
        return json.load(response)


def identify(video, series):
    service, kind = ("sonarr", "series") if series else ("radarr", "movie")
    parsed = arr(service, "parse?title=" + urllib.parse.quote(video.name))
    info = parsed.get("parsedEpisodeInfo" if series else "parsedMovieInfo") or {}
    suffix = ""
    if series:
        episodes = info.get("episodeNumbers", [])
        if len(episodes) != 1 or info.get("seasonNumber", -1) < 0:
            return None
        suffix = f":{int(info['seasonNumber'])}:{int(episodes[0])}"
    imdb = (parsed.get(kind) or {}).get("imdbId") or info.get("imdbId")
    # For manual uploads outside the managed library, require a unique title/year.
    if not imdb:
        title_info = info.get("seriesTitleInfo", {}) if series else info
        title = title_info.get("titleWithoutYear" if series else "movieTitle")
        year = title_info.get("year")
        if not title or not year:
            return None
        rows = arr(service, kind + "/lookup?term=" + urllib.parse.quote(title, safe=""))
        ids = {r.get("imdbId") for r in rows if r.get("year") == year
               and title.casefold() in (r.get("title", "").casefold(), r.get("originalTitle", "").casefold())}
        if len(ids) != 1:
            return None
        imdb = ids.pop()
    if re.fullmatch(r"tt\d{5,12}", imdb or ""):
        return f"{kind}/{imdb}{suffix}"


def probe(video, *options):
    cmd = ["bin/ffprobe", "-v", "error", "-protocol_whitelist", "file",
           "-format_whitelist", "matroska,webm,mov,mp4,m4a,3gp,3g2,mj2,avi,mpegts",
           "-probesize", "1M", "-analyzeduration", "500000", "-select_streams", "s",
           *options, "-of", "json", str(video)]
    return json.loads(subprocess.check_output(cmd, stderr=subprocess.DEVNULL, timeout=180))


def fetch(url):
    req = urllib.request.Request(url, headers={"User-Agent": "AutoMediaSubtitleMatcher/1.0"})
    with client.open(req, timeout=20) as response:
        body = response.read(3_000_001)
        if len(body) > 3_000_000:
            raise ValueError("oversized response")
        return body


def candidates(identity):
    data = json.loads(fetch(f"https://opensubtitles-v3.strem.io/subtitles/{identity}.json"))
    for lang in ("zho", "zht"):
        rows = [r for r in data["subtitles"] if r.get("lang") == lang
                and re.fullmatch(r"https://subs\d*\.strem\.io/[^\s]+", r.get("url", ""))
                and not re.search(r"camrip|hdcam|forced|trailer", str(r.get("subtitleFileName")), re.I)]
        yield from sorted(rows, key=lambda r: not r.get("fpsMilli"))[:3]


def seconds(parts):
    h, m, s, ms = map(int, parts)
    return 3600 * h + 60 * m + s + ms / 1000


def parse_srt(raw, duration):
    text = raw.decode("utf-8-sig").replace("\r", "").strip()
    cues = {}
    for block in re.split(r"\n[ \t]*\n+", text):
        match = CUE.fullmatch(block.strip())
        if not match:
            return None
        parts = match.groups()
        start, stop = seconds(parts[:4]), seconds(parts[4:8])
        if not start < stop <= duration + 5:
            return None
        line = re.sub(r"\{\\[^}]*\}|<[^>]*>", "", parts[8]).strip()
        if re.search(r"https?://|www\.|-->|[\x00<>]", line, re.I):
            return None
        # Dual-language files may contain separate blocks with identical times.
        key = (start, stop)
        if line and (key not in cues or re.search("[一-鿿]", line)):
            cues[key] = (block.strip().splitlines()[1].replace(".", ","), line)
    if len(cues) < 60 or sum(bool(re.search("[一-鿿]", v)) for _, v in cues.values()) < .6 * len(cues):
        return None
    times = sorted(cues)
    if times[-1][1] < .70 * duration:
        return None
    output = "".join(f"{n}\n{cues[k][0]}\n{cues[k][1]}\n\n" for n, k in enumerate(times, 1))
    return [k[0] for k in times], output


def score(starts, reference, duration):
    """Require matching cue starts in several parts of the video, not just one scene."""
    hits = total = aligned = 0
    for fraction in WINDOWS:
        sample = [t for t in reference if -10 <= t - duration * fraction <= 75]
        found = 0
        for t in sample:
            pos = bisect.bisect_left(starts, t - .35)
            found += pos < len(starts) and starts[pos] <= t + .35
        hits += found
        total += len(sample)
        aligned += found >= 3 and found >= .60 * len(sample)
    return hits / total if total >= 12 and hits >= .65 * total and aligned >= 3 else 0


def match(video, series):
    if has_sidecar(video):
        return "sidecar"
    before = video.stat()
    meta = probe(video, "-show_entries", "stream=index:stream_tags=language,title:stream_disposition=forced:format=duration")
    streams = [s for s in meta["streams"] if not s.get("disposition", {}).get("forced")]
    if any(CHINESE.search(" ".join(s.get("tags", {}).values())) for s in streams):
        return "embedded"
    if not streams:
        return "no reference"
    identity = identify(video, series)
    if not identity:
        return "unidentified"
    rows = list(candidates(identity))
    if not rows:
        return "no candidates"
    duration = float(meta["format"]["duration"])
    intervals = ",".join(f"{int(duration * f)}%+75" for f in WINDOWS)
    packets = probe(video, "-read_intervals", intervals, "-show_packets",
                    "-show_entries", "packet=pts_time,stream_index").get("packets", [])
    tracks = [[float(p["pts_time"]) for p in packets if p["stream_index"] == s["index"] and "pts_time" in p]
              for s in streams]
    best, chosen = 0, None
    for row in rows:
        try:
            parsed = parse_srt(fetch(row["url"]), duration)
        except (OSError, ValueError):
            continue
        if not parsed:
            continue
        starts, text = parsed
        quality = max(score(starts, track, duration) for track in tracks)
        if quality and quality > best:
            best, chosen = quality, text
        if best >= .98:
            break
    if chosen is None:
        return "no reliable match"
    result = subprocess.check_output(["opencc", "-c", "t2s.json"], input=chosen.encode(), timeout=15)
    after = video.stat()
    if (after.st_size, after.st_mtime_ns) != (before.st_size, before.st_mtime_ns):
        return "file changed"
    if not result.strip() or has_sidecar(video):
        return "skipped"
    with video.with_suffix(".zh.srt").open("xb") as out:
        out.write(result)
    return f"added {best:.0%}"


def main():
    if not MEDIA.is_mount():
        raise RuntimeError("Drive not mounted")
    previous = json.loads(STATE.read_text()) if STATE.exists() else {}
    retry = {}
    failed = 0
    for folder in ("Movies", "TV"):
        for video in (MEDIA / folder).rglob("*"):
            if video.suffix.lower() not in (".mkv", ".mp4", ".m4v", ".avi", ".ts"):
                continue
            if re.search(r"\b(sample|trailer)\b", video.stem, re.I) or "Private" in video.parts:
                continue
            key = None
            try:
                st = video.stat()
                key = hashlib.sha256(f"{video}:{st.st_size}:{st.st_mtime_ns}".encode()).hexdigest()
                if key in previous and (not previous[key] or previous[key] > time.time()):
                    retry[key] = previous[key]
                    continue
                status = match(video, folder == "TV")
                if status == "sidecar":
                    continue
                print(key[:10], status, flush=True)
                if status == "embedded":
                    retry[key] = 0
                elif not status.startswith("added"):
                    retry[key] = time.time() + 86400
            except Exception as exc:
                failed += 1
                if key:
                    retry[key] = time.time() + 3600
                print("Subtitle check failed", type(exc).__name__, flush=True)
    tmp = STATE.with_suffix(".tmp")
    tmp.write_text(json.dumps(retry))
    tmp.replace(STATE)
    raise SystemExit(bool(failed))


if __name__ == "__main__":
    main()
