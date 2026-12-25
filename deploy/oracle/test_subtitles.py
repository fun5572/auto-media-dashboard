import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import subtitles as sub


def sample_srt():
    blocks = []
    for i in range(1, 100):
        h, remainder = divmod(i * 10, 3600)
        m, s = divmod(remainder, 60)
        stamp = f"{h:02}:{m:02}:{s:02},000 --> {h:02}:{m:02}:{s + 2:02},000"
        blocks.extend([f"{2*i-1}\n{stamp}\nTest", f"{2*i}\n{stamp}\n测试"])
    return "\n\n".join(blocks).encode()


class SubtitlesTest(unittest.TestCase):
    def test_spread_across_scenes(self):
        starts, text = sub.parse_srt(sample_srt(), 1000)
        self.assertEqual(len(starts), 99)
        self.assertNotIn("Test", text)
        self.assertEqual(sub.score(starts, [t + .2 for t in starts], 1000), 1)
        self.assertEqual(sub.score(starts, [t + 3 for t in starts], 1000), 0)
        self.assertEqual(sub.score(starts, starts[:50], 1000), 0)

    def test_invalid_candidates(self):
        raw = sample_srt()
        self.assertIsNone(sub.parse_srt(raw, 2000))
        self.assertIsNone(sub.parse_srt(raw.replace("测试".encode(), b"English"), 1000))
        self.assertIsNone(sub.parse_srt(raw.replace(b"Test", b"https://invalid.example"), 1000))
        with patch.object(sub, "fetch", return_value=b'{"subtitles":[{"lang":"zho","url":"https://subs5.strem.io.bad.invalid/s"}]}'):
            self.assertEqual(list(sub.candidates("movie/tt1234567")), [])

    def test_episode_identity(self):
        info = {"episodeNumbers": [3], "seasonNumber": 2}
        with patch.object(sub, "arr", return_value={"parsedEpisodeInfo": info, "series": {"imdbId": "tt1234567"}}):
            video = Path("Series.S02E03.mkv")
            self.assertEqual(sub.identify(video, True), "series/tt1234567:2:3")
            info["episodeNumbers"].append(4)
            self.assertIsNone(sub.identify(video, True))

    def test_existing_chinese_is_preserved(self):
        with tempfile.TemporaryDirectory() as directory, patch.object(sub, "probe") as probe:
            video = Path(directory, "Film.mkv")
            video.touch()
            sidecar = video.with_suffix(".zh-Hans.default.srt")
            sidecar.write_text("保留")
            self.assertEqual(sub.match(video, False), "sidecar")
            probe.assert_not_called()
            self.assertEqual(sidecar.read_text(), "保留")
            sidecar.unlink()
            probe.return_value = {"streams": [{"tags": {"language": "chi"}}]}
            self.assertEqual(sub.match(video, False), "embedded")

    def test_writes_only_once(self):
        meta = {"streams": [{"index": 2, "tags": {"language": "eng"}}], "format": {"duration": 1000}}
        packets = [{"stream_index": 2, "pts_time": t} for t in range(10, 1000, 10)]
        with (tempfile.TemporaryDirectory() as directory,
              patch.object(sub, "probe", side_effect=[meta, {"packets": packets}]),
              patch.object(sub, "identify", return_value="movie/tt1234567"),
              patch.object(sub, "candidates", return_value=[{"url": "test"}]),
              patch.object(sub, "fetch", return_value=sample_srt()),
              patch.object(sub.subprocess, "check_output", side_effect=lambda cmd, input, timeout: input)):
            video = Path(directory, "Film.mkv")
            video.write_bytes(b"original")
            self.assertEqual(sub.match(video, False), "added 100%")
            self.assertEqual(sub.match(video, False), "sidecar")
            self.assertIn("测试", video.with_suffix(".zh.srt").read_text())
            self.assertEqual(video.read_bytes(), b"original")


if __name__ == "__main__":
    unittest.main()
