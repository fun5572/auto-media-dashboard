import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import manual_library as library


class ManualLibraryTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        target = patch.object(library, "INDEX", Path(tmp.name, "index.json"))
        self.index = target.start()
        self.addCleanup(target.stop)

    @patch.object(library, "arr")
    def test_verified_movie_is_idempotent_and_does_not_count_extras(self, arr):
        arr.side_effect = [{"parsedMovieInfo": {"movieTitle": "Example", "year": 2026}},
                           [{"title": "Example", "originalTitle": "示例", "year": 2026, "tmdbId": 77},
                            {"title": "Example", "year": 2015, "tmdbId": 13}]]
        files = [(Path("release/Example.2026.mkv"), 100), (Path("sample.mkv"), 5),
                 (Path("cover.png"), 12), (Path("Example.zh.srt"), 2)]
        library.record_verified("Movies", files)
        library.record_verified("Movies", files)
        row, = json.loads(self.index.read_text()).values()
        self.assertEqual((row["title"], row["sizeOnDisk"], row["tmdbId"]), ("示例", 100, 77))
        self.assertLess(row["id"], 0)
        self.assertEqual(arr.call_count, 2)
        self.assertNotIn("release/", self.index.read_text())

    @patch.object(library, "arr")
    def test_no_private_lookup_or_record(self, arr):
        library.record_verified("Private/JAV", [(Path("example.mp4"), 100)])
        arr.assert_not_called()
        self.assertFalse(self.index.exists())

    @patch.object(library, "arr")
    def test_episodes_group_by_series(self, arr):
        arr.return_value = {"series": {"tvdbId": 9}, "parsedEpisodeInfo": {
            "seriesTitleInfo": {"titleWithoutYear": "Series", "year": 2026}}}
        library.record_verified("TV", [(Path("s01e01.mkv"), 10), (Path("s01e02.mkv"), 11)])
        row, = json.loads(self.index.read_text()).values()
        self.assertEqual((row["service"], row["episodes"], row["sizeOnDisk"]), ("sonarr", "2 集", 21))

    @patch.object(library, "arr", side_effect=TimeoutError)
    def test_metadata_outage_keeps_filename(self, _):
        library.record_verified("Movies", [(Path("film.mp4"), 123)])
        row, = json.loads(self.index.read_text()).values()
        self.assertEqual(row["title"], "film")


if __name__ == "__main__":
    unittest.main()
