"""Keep service credentials on the local API connection."""
import json
import urllib.request
import xml.etree.ElementTree as ET


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def local_client(*handlers):
    return urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect, *handlers)


def arr(service, endpoint, *, post=None, timeout=20):
    port = {"radarr": 7878, "sonarr": 8989}[service]
    key = ET.parse(f"state/{service}/config.xml").findtext("ApiKey")
    req = urllib.request.Request(f"http://127.0.0.1:{port}/{service}/api/v3/{endpoint}",
                                 data=json.dumps(post).encode() if post is not None else None,
                                 headers={"X-Api-Key": key, "Content-Type": "application/json"})
    with local_client().open(req, timeout=timeout) as response:
        return json.load(response)
