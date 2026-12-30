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
                 total_size=2**31, amount_left=2**30, completed=0, num_seeds=1)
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
            api.side_effect = [{"totalRecords": 0}, [dict(id=1, monitored=True, qualityProfileId=1, path='/library/media/TV/Example')],
                               {"records": [missing]}, {"name": "Any"}, [sd, dict(hd, seeders=2), hd]]
            ep.start(state, {}, 50*2**30, 1000)
            resolve.assert_called_once_with(hd)
            self.assertEqual(state["active"]["quality"], "WEBDL-1080p")

    def test_speed_profile_prefers_seeds_per_gib_across_formats(self):
        hd = dict(fullSeason=False, size=3*2**30, qualityWeight=800, seeders=31)
        uhd = dict(hd, size=8*2**30, qualityWeight=1500, seeders=40)
        self.assertLess(ep.rank(hd, True), ep.rank(uhd, True))
        self.assertLess(ep.rank(dict(uhd, seeders=100), True), ep.rank(hd, True))
        self.assertLess(ep.rank(hd, True), ep.rank(dict(hd, qualityWeight=1100, seeders=8), True))
        self.assertLess(ep.rank(uhd, False), ep.rank(hd, False))

    def test_metadata_timeout_only_shortened_for_speed_profile(self):
        with patch.object(ep, "retry") as retry:
            for speed in (False, True):
                state = dict(active=dict(self.job, updated=0, speed=speed))
                ep.tick(state, self.torrent(state="metaDL"), 40*2**30, ep.METADATA_WAIT + 1)
                self.assertEqual(retry.call_count, int(speed))

    def test_sustained_slow_probes_before_switching(self):
        self.files[0]["priority"] = 0
        job = dict(self.job, speed=True, index=1, updated=0)
        state = dict(active=job, held={}, skip={})
        row = dict(approved=True, downloadAllowed=True, fullSeason=False, mappedSeriesId=1, seeders=31,
                   mappedSeasonNumber=1, mappedEpisodeNumbers=[2], size=2**30,
                   quality={"quality": {"name": "HDTV-1080p"}})
        free = 40*2**30
        torrents = self.torrent(progress=.1, completed=1000, dlspeed=100)
        other = 'b'*40
        with patch.object(ep, "stop") as stop, patch.object(ep, "save"), patch.object(ep, "son", return_value=[row]), \
                patch.object(ep, "qb", return_value=self.files) as qb, patch.object(ep, "magnet", return_value=(other, 'magnet:')):
            ep.tick(state, torrents, free, 0)
            ep.tick(state, torrents, free, ep.SPEED_WINDOW - 1)
            self.assertNotIn("probe", job)
            torrents[job["hash"]]["completed"] += 5000
            ep.tick(state, torrents, free, ep.SPEED_WINDOW)
            self.assertEqual(job["probe"]["hash"], other)
            self.assertEqual(qb.call_args.kwargs["stopCondition"], "MetadataReceived")
            stop.assert_not_called()
            torrents[other] = dict(hash=other, category=ep.CATEGORY, save_path=ep.directory(other),
                                   total_size=2**30, state="stoppedDL")
            ep.tick(state, torrents, free, ep.SPEED_WINDOW + 30)
            stop.assert_called_once_with(job["hash"])
            self.assertEqual(state["active"]["hash"], other)
            self.assertNotIn("index", state["active"])
            self.assertTrue(state["active"]["switched"])
            self.assertEqual(state["held"]["42"], [job["hash"]])

    def test_no_switch_when_recovered_paused_or_almost_done(self):
        self.files[0]["priority"] = 0
        for change in [dict(dlspeed=ep.SLOW), dict(progress=.6), dict(state="stoppedDL"),
                       dict(completed=ep.SPEED_WINDOW * ep.SLOW)]:
            t = self.torrent(**{"progress": .1, "completed": 1000, "dlspeed": 100, **change})
            job = dict(self.job, speed=True, index=1, updated=0, sample=[0, 0])
            with patch.object(ep, "qb", return_value=self.files), patch.object(ep, "request_source") as source:
                ep.tick(dict(active=job), t, 40*2**30, ep.SPEED_WINDOW)
                source.assert_not_called()

    def test_probe_timeout_or_mismatched_episode_keeps_original(self):
        self.files[0]["priority"] = 0
        other = 'b'*40
        for phase in ("metaDL", "stoppedDL"):
            probe = dict(self.job, hash=other, updated=0)
            job = dict(self.job, speed=True, index=1, updated=0, probe=probe)
            state = dict(active=job, held={}, skip={})
            torrents = self.torrent(progress=.1, completed=1000, dlspeed=100)
            torrents[other] = dict(hash=other, category=ep.CATEGORY, save_path=ep.directory(other),
                                   total_size=2**30, state=phase)
            def files(endpoint):
                return self.files[:1] if endpoint.endswith(other) else self.files
            with patch.object(ep, "stop") as stop, patch.object(ep, "qb", side_effect=files):
                ep.tick(state, torrents, 40*2**30, ep.METADATA_WAIT + 1)
                self.assertIs(state["active"], job)
                self.assertNotIn("probe", job)
                self.assertEqual(state["held"]["42"], [other])
                if phase == "metaDL":
                    stop.assert_called_once_with(other)
                else:
                    stop.assert_not_called()
