import contextlib
import hashlib
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import episodes as ep


def video(index, name):
    return dict(index=index, name=name, size=1024**3, priority=1, progress=0)


class EpisodesTest(unittest.TestCase):
    def setUp(self):
        self.job = dict(series=1, season=1, number=2, episode=42, pack=True,
                        hash='a'*40, folder='Example', quality='WEBDL-1080p')
        self.files = [video(0, 'TV/Example.S01E01.mkv'), video(1, 'TV/Example.S01E02.mkv')]

    def test_pack_only_target(self):
        self.assertEqual(ep.select(self.job, self.files)['index'], 1)
        self.assertIsNone(ep.select(self.job, self.files[:1]))
        self.assertIsNone(ep.select(self.job, self.files + [video(3, 'Other.S01E02.mp4')]))
        for name in ['S02E02.mkv', 'S01E02E03.mkv', 'S01E02-03.mkv', 'S01E02.sample.mkv',
                     'S01E02.exe', '../S01E02.mkv', '/S01E02.mkv', 'unknown.mp4']:
            self.assertIsNone(ep.select(self.job, [video(0, name)]), name)

    def test_resolution_and_free_space(self):
        row = dict(approved=True, seeders=4, mappedSeriesId=1, mappedSeasonNumber=1,
                   mappedEpisodeNumbers=[2], size=2**30, fullSeason=False, downloadAllowed=True)
        self.assertTrue(ep.eligible(row, self.job, ep.RESERVE + 2**30))
        self.assertFalse(ep.eligible(row, self.job, ep.RESERVE))
        for kw in [dict(approved=False), dict(seeders=0), dict(mappedEpisodeNumbers=[1,2]),
                   dict(mappedSeriesId=10), dict(mappedSeasonNumber=2)]:
            self.assertFalse(ep.eligible(dict(row, **kw), self.job, 99*2**30))
        self.assertTrue(ep.eligible(dict(row, fullSeason=True, size=80*2**30), self.job, 20*2**30))

    def test_verify_drive_before_cleanup(self):
        with tempfile.TemporaryDirectory() as folder:
            p = Path(folder) / 'test.mkv'
            p.write_bytes(b'12345')
            session = p.with_suffix('.session')
            session.touch()
            meta = dict(Size=5, Hashes={'md5': hashlib.md5(b'12345').hexdigest()})
            with patch.object(ep, 'resumable', return_value=session), patch.object(ep, 'rclone') as rc:
                for bad in [dict(meta, Size=6), dict(meta, Hashes={'md5': 'no'})]:
                    rc.return_value = json.dumps(bad)
                    with self.assertRaises(ValueError):
                        ep.verify(p, 'gdrive:AutoMedia/TV/test.mkv', io.StringIO())
                    self.assertTrue(p.exists() and session.exists())
                rc.return_value = json.dumps(meta)
                log = io.StringIO()
                ep.verify(p, 'gdrive:AutoMedia/TV/test.mkv', log)
                self.assertIn('Upload finished successfully:', log.getvalue())
                self.assertFalse(session.exists())
                self.assertTrue(p.exists())

    def test_no_audio_never_accepted(self):
        with patch.object(ep.subprocess, 'run') as runner:
            runner.return_value.returncode = 0
            runner.return_value.stdout = b'{"streams":[{"codec_type":"video"}]}'
            self.assertFalse(ep.playable('demo.mkv'))
            runner.return_value.stdout = b'{"streams":[{"codec_type":"video"},{"codec_type":"audio"}]}'
            self.assertTrue(ep.playable('demo.mkv'))

    def torrent(self, **changes):
        key = self.job['hash']
        t = dict(hash=key, save_path=ep.directory(key), category=ep.CATEGORY, state='downloading',
                 total_size=2**31, amount_left=2**30, completed=0)
        return {key: dict(t, **changes)}

    def test_low_disk_stops_only_active_job_then_resumes(self):
        self.files[0]['priority'] = 0
        state = dict(active=dict(self.job, index=1))
        with patch.object(ep, 'stop') as stop, patch.object(ep, 'qb', return_value=self.files) as qb:
            ep.tick(state, self.torrent(), ep.RESERVE - 1, 23)
            stop.assert_called_once_with(self.job['hash'])
            self.assertTrue(state['active']['ready'])
            ep.tick(state, self.torrent(state='stoppedDL'), ep.RESERVE + 2**30, 25)
            qb.assert_called_with('start', hashes=self.job['hash'])
            self.assertFalse(state['active']['ready'])
            ep.tick({}, {}, ep.RESERVE - 1, 29)
            stop.assert_called_once()

    def test_stall_keeps_partial_and_skips_same_hash(self):
        self.files[0]['priority'] = 0
        state = dict(active=dict(self.job, index=1, updated=100, bytes=90), skip={}, held={})
        with patch.object(ep, 'stop') as stop, patch.object(ep, 'qb', return_value=self.files) as qb:
            ep.tick(state, self.torrent(completed=90), 40*2**30, 101 + ep.STALL)
            stop.assert_called_once_with(self.job['hash'])
            self.assertNotIn('active', state)
            self.assertIn(self.job['hash'], state['skip'])
            self.assertEqual(state['held']['42'], [self.job['hash']])
            self.assertFalse(any(c.args[0] == "delete" for c in qb.call_args_list))

    def test_never_operates_on_unowned_torrents(self):
        with patch.object(ep, 'qb') as qb:
            for changes in [dict(category="manual-tv"), dict(save_path="/downloads")]:
                with self.assertRaises(ValueError):
                    ep.tick(dict(active=self.job), self.torrent(**changes), 99*2**30, 100)
            qb.assert_not_called()

    def test_wait_for_sonarr_import_and_reverify_before_delete(self):
        with tempfile.TemporaryDirectory() as tmp, contextlib.chdir(tmp), \
                patch.object(ep, 'save'), patch.object(ep, 'playable', return_value=True), \
                patch.object(ep, 'verify') as verify, patch.object(ep, 'qb') as qb, \
                patch.object(ep, 'son') as son:
            Path("logs").mkdir()
            path = Path("downloads/qb", ep.CATEGORY, self.job["hash"], self.files[1]["name"])
            path.parent.mkdir(parents=True)
            path.write_bytes(b'1234')
            verify.return_value = ep.version(path)
            state = dict(active=self.job, held={})
            video_file = dict(self.files[1], size=4)
            show = dict(path='/library/media/TV/Example', seasonFolder=True)
            record = dict(hasFile=False, seriesId=1, seasonNumber=1, episodeNumber=2)
            file = dict(path='/library/media/TV/Example/Season 01/Example - S01E02 [WEBDL-1080p].mkv')
            son.side_effect = [show, record, show, dict(record, hasFile=True, episodeFileId=10), file]
            qb.return_value = list(self.torrent(state='stoppedUP').values())
            ep.complete(state, self.job, video_file, 1)
            self.assertIn('verified', self.job)
            qb.assert_not_called()
            ep.complete(state, self.job, video_file, 2)
            self.assertEqual(verify.call_count, 2)
            qb.assert_called_with("delete", hashes=self.job["hash"], deleteFiles="true")
            self.assertNotIn("active", state)
            with patch.object(ep, 'start') as start:
                ep.tick(state, {}, 50*2**30, 3)
                start.assert_not_called()
                path.unlink()
                ep.tick(state, {}, 50*2**30, 4)
                start.assert_called_once()

    def test_use_sonarr_quality_before_seeder_count(self):
        state = dict(wait={}, skip={})
        missing = dict(seriesId=1, id=42, seasonNumber=1, episodeNumber=2, monitored=True, hasFile=False)
        row = dict(approved=True, downloadAllowed=True, fullSeason=False, mappedSeriesId=1,
                   mappedSeasonNumber=1, mappedEpisodeNumbers=[2], size=2**30)
        hd = dict(row, qualityWeight=1101, seeders=27, quality={"quality": {"name": "WEBDL-1080p"}})
        sd = dict(row, qualityWeight=201, seeders=33, quality={"quality": {"name": "WEBRip-480p"}})
        with patch.object(ep, 'son') as api, patch.object(ep, 'qb'), patch.object(ep, 'save'), \
                patch.object(ep, 'magnet', return_value=('a'*40, 'magnet:')) as resolve:
            api.side_effect = [{"totalRecords": 0}, [dict(id=1, monitored=True, path='/library/media/TV/Example')],
                               {"records": [missing]}, [sd, dict(hd, seeders=2), hd]]
            ep.start(state, {}, 50*2**30, 1000)
            resolve.assert_called_once_with(hd)
            self.assertEqual(state["active"]["quality"], "WEBDL-1080p")
