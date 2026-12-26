import contextlib
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import Mock, patch

import drive_upload as drive


def reply(status, ack=0, **headers):
    response = Mock(status=status)
    if ack:
        headers["Range"] = f"bytes=0-{ack - 1}"
    response.getheader.side_effect = headers.get
    response.read.return_value = b"<html>Sorry...</html>" if status == 429 else b""
    return response


class UploadTest(unittest.TestCase):
    def setUp(self):
        stack = contextlib.ExitStack()
        self.addCleanup(stack.close)
        root = Path(stack.enter_context(tempfile.TemporaryDirectory()))
        self.path = root / "test.mkv"
        self.path.write_bytes(b"0123456789")
        self.before = drive.version(self.path)
        self.remote = "gdrive:AutoMedia/Movies/test.mkv"
        self.log = io.StringIO()
        self.requests = []
        stack.enter_context(patch.object(drive, "SESSIONS", root / "sessions"))
        stack.enter_context(patch.object(drive, "CHUNK", 4))
        stack.enter_context(patch.object(drive, "authorization", return_value="test"))
        stack.enter_context(patch.object(drive.time, "sleep"))
        stack.enter_context(contextlib.redirect_stdout(self.log))
        self.conn = stack.enter_context(patch.object(drive.http.client, "HTTPSConnection")).return_value
        self.conn.request.side_effect = self.record
        self.rclone = stack.enter_context(patch.object(drive, "rclone", return_value=b"[]"))
        self.start = stack.enter_context(patch.object(
            drive, "start_session", return_value="https://www.googleapis.com/upload/drive/v3/files?session=test"))

    def record(self, method, url, body, headers):
        self.requests.append((headers["Content-Range"], body))

    def upload(self):
        return drive.resumable(self.path, self.remote, self.before, self.log)

    def test_html_rate_limit_probes_partial_chunk(self):
        self.conn.getresponse.side_effect = [
            reply(308), reply(308, 4), reply(429, **{"Retry-After": "40"}),
            reply(308, 6), reply(200)]
        self.upload()
        self.assertEqual(self.requests, [
            ("bytes */10", b""), ("bytes 0-3/10", b"0123"), ("bytes 4-7/10", b"4567"),
            ("bytes */10", b""), ("bytes 6-9/10", b"6789")])
        self.assertGreaterEqual(drive.time.sleep.call_args.args[0], 40)
        self.assertNotIn("session=test", self.log.getvalue())
        self.assertIn("60.00%", self.log.getvalue())

    def test_process_restart_uses_saved_session(self):
        self.conn.getresponse.side_effect = [reply(308), reply(308, 4), KeyboardInterrupt()]
        with self.assertRaises(KeyboardInterrupt):
            self.upload()
        self.conn.getresponse.side_effect = [reply(308, 4), reply(308, 8), reply(201)]
        self.upload()
        self.start.assert_called_once()
        self.assertEqual(self.requests[-3:], [
            ("bytes */10", b""), ("bytes 4-7/10", b"4567"), ("bytes 8-9/10", b"89")])

    def test_lost_completion_response(self):
        self.conn.getresponse.side_effect = [reply(308, 8), TimeoutError(), reply(200)]
        self.upload()
        self.assertEqual(self.requests[-1], ("bytes */10", b""))
        self.assertEqual(len(self.requests), 3)

    def test_persistent_limit_keeps_checkpoint_and_bounds_requests(self):
        self.conn.getresponse.side_effect = [reply(308, 4)] + [reply(429) for _ in range(6)]
        with self.assertRaises(RuntimeError):
            self.upload()
        self.assertEqual(len(list(drive.SESSIONS.glob("*.session"))), 1)
        self.assertEqual([int(c.args[0]) for c in drive.time.sleep.call_args_list],
                         [15, 30, 60, 120, 240, 480])
        self.assertEqual([data for _, data in self.requests if data], [b"4567"])

    def test_existing_object_not_overwritten(self):
        item = {"Name": self.path.name, "Size": 10, "IsDir": False}
        self.rclone.return_value = json.dumps([item])
        self.upload()
        self.start.assert_not_called()
        self.conn.request.assert_not_called()
        self.rclone.return_value = json.dumps([item, item])
        with self.assertRaises(ValueError):
            self.upload()

    def test_expired_session_only_recreated_after_rechecking_folder(self):
        self.conn.getresponse.side_effect = [reply(404)]
        with self.assertRaises(RuntimeError):
            self.upload()
        self.assertEqual(list(drive.SESSIONS.iterdir()), [])
        self.start.assert_called_once()

    def test_session_cannot_redirect_credentials(self):
        self.start.return_value = "https://www.googleapis.com.example.org/upload/drive/v3/files"
        with self.assertRaises(ValueError):
            self.upload()
        self.conn.request.assert_not_called()


if __name__ == "__main__":
    unittest.main()
