"""Keep service credentials on the local API connection."""
import urllib.request


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        return None


def local_client(*handlers):
    return urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect, *handlers)
