"""Record verified manual uploads for the dashboard without adding monitored titles."""
import hashlib
import json
from pathlib import Path
import re
from urllib.parse import quote

from local_api import arr

INDEX = Path("logs/manual-library.json")
VIDEO = {".mkv", ".mp4", ".m4v", ".avi", ".ts", ".mov", ".webm", ".m2ts", ".wmv", ".flv"}


def describe(video, series):
    service, kind = ("sonarr", "series") if series else ("radarr", "movie")
    item = {"service": service, "title": video.stem, "year": 0, "hasFile": True, "status": "manual"}
    try:
        parsed = arr(service, "parse?title=" + quote(video.name))
        info = parsed.get("parsedEpisodeInfo" if series else "parsedMovieInfo") or {}
        if series:
            info = info.get("seriesTitleInfo") or {}
        title = info.get("titleWithoutYear" if series else "movieTitle")
        year = info.get("year") or 0
        if title:
            item.update(title=title, year=year)
        match = parsed.get(kind)
        if not match and title and year:
            rows = arr(service, kind + "/lookup?term=" + quote(title, safe=""))
            exact = [r for r in rows if r.get("year") == year and title.casefold() in
                     ((r.get("title") or "").casefold(), (r.get("originalTitle") or "").casefold())]
            if len(exact) == 1:
                match = exact[0]
        if match:
            field = "tvdbId" if series else "tmdbId"
            item[field] = match.get(field) or 0
            item["year"] = match.get("year") or year
            original = match.get("originalTitle") or ""
            if re.search("[一-鿿]", original):
                item["title"] = original
            for image in match.get("images") or []:
                if image.get("coverType") == "poster" and image.get("remoteUrl"):
                    item["posterUrl"] = image["remoteUrl"]
                    break
    except Exception as exc:
        # Metadata outages must not lose a verified upload or leave the download stuck.
        print("Manual library metadata unavailable", type(exc).__name__, flush=True)
    return item


def record_verified(folder, files):
    if folder not in ("Movies", "TV"):
        return
    videos = [(p, size) for p, size in files if size > 0 and p.suffix.lower() in VIDEO
              and not re.search(r"\b(sample|trailer)\b", p.stem, re.I)]
    if not videos:
        return
    library = json.loads(INDEX.read_text()) if INDEX.exists() else {}
    for video, size in videos:
        fingerprint = hashlib.sha256(f"{folder}/{video}".encode()).hexdigest()
        if any(fingerprint in row["files"] for row in library.values()):
            continue
        item = describe(video, folder == "TV")
        identity = item.get("tmdbId") or item.get("tvdbId") or (item["title"].casefold(), item["year"])
        key = hashlib.sha256(f"{folder}/{identity}".encode()).hexdigest()[:12]
        row = library.setdefault(key, dict(item, id=-int(key, 16), files={}))
        row["files"][fingerprint] = size
        row["sizeOnDisk"] = sum(row["files"].values())
        if folder == "TV":
            row["episodes"] = f'{len(row["files"])} 集'
    tmp = INDEX.with_suffix(".tmp")
    tmp.write_text(json.dumps(library, ensure_ascii=False))
    tmp.replace(INDEX)
