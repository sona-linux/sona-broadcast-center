"""The words, the keys and what can be pasted, without a window or a sound."""

import datetime
import os
import sys
import tempfile
import unittest

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from sona_broadcast import clipboard, dialogs, keys, words  # noqa: E402
from sona_broadcast.window import Window  # noqa: E402

SONG = {"path": "/one.mp3", "title": "One", "artist": "A", "length": 61.2}


class Address(unittest.TestCase):
    def test_what_a_station_sends_can_be_pasted_whole(self):
        for typed, wanted in (
                ("radio.example.com", ("radio.example.com", 8000, "/live", False)),
                ("radio.example.com:8005", ("radio.example.com", 8005, "/live", False)),
                ("radio.example.com:8005/dj", ("radio.example.com", 8005, "/dj", False)),
                ("https://radio.example.com/a", ("radio.example.com", 443, "/a", True)),
                ("http://radio.example.com:8005/", ("radio.example.com", 8005, "/", False))):
            self.assertEqual(dialogs.address(typed, 8000, "/live", False), wanted, typed)

    def test_the_simple_buttons_exist(self):
        self.assertLessEqual(keys.SIMPLE, set(keys.BY_NAME))


class Keys(unittest.TestCase):
    def test_every_action_is_there_once(self):
        names = [a.name for a in keys.ACTIONS]
        self.assertEqual(len(names), len(set(names)))
        for a in keys.ACTIONS:
            self.assertTrue(callable(getattr(Window, "act_" + a.name, None)), a.name)
            self.assertIn(a.row, [row for _title, row in keys.MENUS])
            self.assertIn(a.words.replace("_", ""), keys.help_text())
        self.assertLessEqual(keys.ONCE, set(names))

    def test_no_key_does_two_things(self):
        for part in ("", "order", "jingles"):
            all_keys = [k for a in keys.ACTIONS if a.part in ("", part) for k in a.keys]
            self.assertEqual(sorted(all_keys), sorted(set(all_keys)), part)
        self.assertFalse([k for a in keys.ACTIONS for k in a.keys if keys.jingle_of(k)])
        # Linda and other screen readers take these in a list.
        self.assertFalse([k for a in keys.ACTIONS for k in a.keys if len(k.removeprefix("Shift+")) == 1])

    def test_letters_for_alt(self):
        for row in {a.row for a in keys.ACTIONS}:
            letters = [a.words[a.words.index("_") + 1].lower() for a in keys.ACTIONS if a.row == row]
            self.assertEqual(sorted(letters), sorted(set(letters)), row)

    def test_copy_and_paste(self):
        self.assertEqual(keys.find("Control+C", "order").name, "copy")
        self.assertEqual(keys.find("Control+C", "jingles").name, "copy")
        self.assertEqual(keys.find("Control+V", "jingles").name, "paste")
        self.assertEqual(keys.find("Control+X", "order").name, "pick_up")
        self.assertIsNone(keys.find("Control+X", "jingles"))


class Words(unittest.TestCase):
    def test_times(self):
        self.assertEqual([words.clock(8), words.clock(231), words.clock(3723)], ["0:08", "3:51", "1:02:03"])
        self.assertEqual([words.left(1), words.left(59.2), words.left(75)], ["1 second", "59 seconds", "1:15"])
        self.assertEqual([words.length(95), words.length(2700), words.length(3900)],
                         ["1 minute 35 seconds", "45 minutes", "1 hour 5 minutes"])

    def test_lines(self):
        self.assertEqual(words.line(SONG, False), "One, A, 1:01")
        talk = {"path": "", "title": "Talk break"}
        self.assertEqual(words.line(talk, True), "Next: Talk break")
        self.assertEqual(words.line(dict(talk, state="played"), False), "Talk break, done")
        place = {"path": "#X", "title": "Start recording: Friday", "record": {"name": "Friday", "folder": ""}}
        self.assertEqual(words.line(place, True), "Next: Start recording: Friday")
        stop = {"path": "#Y", "title": "Stop recording", "record": {"name": "", "folder": "", "stop": True}}
        self.assertEqual(words.line(stop, False), "Stop recording")
        self.assertEqual(words.line(dict(place, state="played", at="2026-12-26T20:05:09Z"), False), "Start recording: Friday, done")
        self.assertEqual(words.line(SONG, True), "Next: One, A, 1:01")
        self.assertEqual(words.line(dict(SONG, missing=True), False), "Missing: One, A, 1:01")

    def test_added(self):
        self.assertEqual(words.added({"ok": True, "added": 1, "seconds": 61}, SONG, SONG), "Added: One by A, after One.")
        self.assertEqual(words.added({"ok": True, "added": 3, "seconds": 600, "next": True, "bad": ["x.txt"]}),
                         "Added 3 songs, 10 minutes. They are next. Not usable: x.txt.")
        self.assertEqual(words.added({"ok": False, "why": "nothing-found", "bad": list("abcde")}),
                         "There was no song in it. Not usable: a, b, c, and 2 more.")


class Stations(unittest.TestCase):
    def test_several_at_once(self):
        some = [{"id": 1, "station": "A", "state": "on"}, {"id": 2, "station": "B", "state": "on"},
                {"id": 3, "station": "C", "state": "retrying", "why": "login"}]
        self.assertEqual(words.stream({"state": "on", "stations": some[:2]}), "You are on the air at A and B.")
        self.assertIn("C is NOT connected", words.stream({"state": "on", "stations": some}))
        self.assertIn("OFF the air", words.stream({"state": "retrying", "stations": some[2:]}))
        self.assertEqual(words.stream({"state": "off", "stations": []}), "You are not on the air.")
        self.assertEqual(words.both(["A", "B", "C"]), "A, B and C")

    def test_every_note_has_words(self):
        for what in ("on", "back", "failed", "lost", "still", "refused", "losing"):
            for still in (False, True):
                n = {"what": f"stream-{what}", "station": "Radio", "why": "login", "still": still and what != "losing"}
                self.assertIn("Radio" if what not in ("lost", "still") or still else "air", words.note(n)[1])


class Stations(unittest.TestCase):
    def test_names(self):
        st = {"label": "Mine", "name": "Public", "host": "a.example", "port": 8000, "mount": "/"}
        self.assertEqual(words.called(st), "Mine")
        self.assertEqual(words.called(dict(st, label="")), "Public")
        self.assertEqual(words.called(dict(st, label="", name="")), "a.example")
        self.assertEqual(words.station(st, "on"), "Mine, on the air now. a.example, port 8000, /")


class OnTheAirByItself(unittest.TestCase):
    def test_what_is_said(self):
        self.assertEqual(words.schedule_air({}), "")
        self.assertEqual(words.schedule_air({"connecting": None, "connected": None}), "")
        self.assertEqual(words.schedule_air({"connecting": ["A", "B"]}), " It is being connected to A and B.")
        self.assertEqual(words.schedule_air({"connecting": ["A"], "connected": ["B"]}),
                         " It is being connected to A. You are on the air at B already.")


class Progress(unittest.TestCase):
    def test_what_is_said(self):
        self.assertEqual(words.reading({"songs": 1200}), "Scanning. 1200 songs found so far.")
        self.assertEqual(words.reading({"of": 30}), "Reading the files. 0 of 30 are ready.")
        self.assertEqual(words.note({"what": "scanning", "entry": "Rock"})[1],
                         "Scanning the folders of Rock. 0 songs found so far.")
        self.assertEqual(words.note({"what": "generating", "of": 24})[1], "Generating playlists. 24 to make.")
        self.assertEqual(words.note({"what": "generating", "of": 24, "count": 7})[1], "Generating playlists. 7 of 24 are ready.")
        self.assertEqual(words.note({"what": "generating", "of": 24, "songs": 300})[1],
                         "Generating playlists. 0 of 24 are ready. 300 songs read so far.")

    def test_what_was_added(self):
        here = os.path.dirname(os.path.abspath(__file__))
        self.assertEqual(words.scanned([here], 0), "Added: the folder tests. There is no song in it now.")
        self.assertEqual(words.scanned([here], 1), "Added: the folder tests, 1 song.")
        self.assertEqual(words.scanned(["/a/One.mp3"], 1), "Added: One.")
        self.assertEqual(words.scanned(["/a/List.m3u8"], 12), "Added: List, 12 songs.")
        self.assertEqual(words.scanned(["/a", "/b"], 40), "Added: 2 files or folders, 40 songs.")


class Recording(unittest.TestCase):
    def test_what_is_said(self):
        n = {"what": "recorded", "file": "/home/a/Music/Sona Broadcasts/Show 2026-12-26 20-05.mp3", "seconds": 3900}
        self.assertEqual(words.note(n)[1], "Recorded 1 hour 5 minutes. It is called Show 2026-12-26 20-05, in the folder "
                         "Sona Broadcasts.")
        self.assertEqual(words.note({"what": "record-failed", "why": "record-folder"})[1],
                         "It is NOT recorded. " + words.WHY["record-folder"])
        self.assertIn("any more. The disk is full. What was recorded until then is in Show",
                      words.note(dict(n, what="record-failed", why="disk-full"))[1])
        self.assertTrue(words.note(dict(n, count=12))[1].endswith("Sona Broadcasts. Its cue sheet has 12 titles."))
        self.assertEqual(words.note({"what": "part", "track": SONG}), ("Now: One by A.", "One by A"))
        for what in ("no-cue", "cue-failed"):
            self.assertIn("cue sheet", words.note({"what": what, "track": SONG, "file": "/a/b.mp3"})[1])
        self.assertEqual(words.note({"what": "recording", "file": "/a/b.mp3"})[1], "Recording.")
        self.assertEqual(words.note({"what": "recording", "file": "/a/b.mp3", "why": "place"})[1], "Recording b.")
        n = {"what": "record-not-begun", "file": "Vol. 2", "why": "disk-full"}
        self.assertEqual(words.note(n)[1], "The recording Vol. 2 did NOT start. The disk is full.")
        self.assertIn("in its folder", words.note({"what": "record-not-begun", "why": "record-folder"})[1])
        self.assertTrue(words.note(dict(n, still=True))[1].endswith("The recording from before goes on."))
        self.assertIn("missing", words.note({"what": "record-gaps", "file": "/a/b.mp3"})[1])


class Schedule(unittest.TestCase):
    ENTRY = {"id": 1, "on": True, "name": "Morning", "minute": 390, "days": [0, 2, 4], "paths": ["/a", "/b"],
             "take": "songs", "count": 10, "mix": True, "start": "after"}

    def test_times_that_are_typed(self):
        for typed, wanted in (("6:30 PM", 1110), ("6:30pm", 1110), ("6 p.m.", 1080), ("12 AM", 0), ("12:05 pm", 725),
                              ("18:30", 1110), ("1830", 1110), ("6", 360), ("06.15", 375), ("noon", 720), ("Midnight", 0),
                              ("", None), ("25:00", None), ("6:75", None), ("13 PM", None), ("0 am", None), ("soon", None)):
            self.assertEqual(words.minute_of(typed), wanted, typed)
        for n in range(0, 1440, 7):
            self.assertEqual(words.minute_of(words.minute(n)), n)

    def test_days(self):
        self.assertEqual([words.days(d) for d in (list(range(7)), [0, 1, 2, 3, 4], [5, 6], [6], [0, 2, 4])],
                         ["every day", "Monday to Friday", "Saturday and Sunday", "every Sunday",
                          "every Monday, Wednesday and Friday"])

    def test_a_line(self):
        self.assertEqual(words.entry(self.ENTRY), f"{words.minute(390)}, every Monday, Wednesday and Friday: Morning, "
                         "10 songs each time, mixed, after the song that is playing")
        self.assertTrue(words.entry(dict(self.ENTRY, on=False, take="one")).startswith("Off: "))

    def test_what_is_next(self):
        friday = datetime.datetime(2027, 1, 1, 6, 30)
        late = dict(self.ENTRY, name="Late", minute=1380)
        six = words.minute(390)
        for now, some, wanted in (
                (friday, [self.ENTRY, late], f"Next: Late, today at {words.minute(1380)}."),
                (friday, [self.ENTRY], f"Next: Morning, on Monday at {six}."),
                (friday.replace(hour=5), [self.ENTRY], f"Next: Morning, today at {six}."),
                (friday, [dict(self.ENTRY, days=[4])], f"Next: Morning, next Friday at {six}."),
                (friday, [dict(self.ENTRY, days=[5])], f"Next: Morning, tomorrow at {six}."),
                (friday, [dict(self.ENTRY, on=False)], ""), (friday, [], "")):
            self.assertEqual(words.next_entry(some, now), wanted)

    def test_dates(self):
        for typed, wanted in (("December 1", "12-01"), ("dec 1st", "12-01"), ("1 December", "12-01"), ("2nd of Jan", "01-02"),
                              ("12/24", "12-24"), ("Feb 29", "02-29"), ("Feb 30", None), ("13/1", None), ("soon", None), ("", None)):
            self.assertEqual(words.date_of(typed), wanted, typed)
        self.assertEqual([words.date(d) for d in ("12-01", "01-22", "03-13", "11-11")],
                         ["December 1st", "January 22nd", "March 13th", "November 11th"])
        self.assertEqual(words.date_of(words.date("10-31")), "10-31")

    def test_twelve_hours(self):
        self.assertEqual([words.minute(n) for n in (0, 390, 720, 1110, 1439)],
                         ["12:00 AM", "6:30 AM", "12:00 PM", "6:30 PM", "11:59 PM"])

    ROTATION = dict(ENTRY, take="hours", minute=0, until=0, days=list(range(7)), name="All", months=[])

    def test_a_rotation(self):
        r = self.ROTATION
        self.assertEqual(words.entry(r), "All day, every day: All, a playlist for each hour, from 2 in turn, mixed, after the "
                         "song that is playing")
        self.assertTrue(words.entry(dict(r, minute=1320, until=120, days=[4], months=[6, 7])).startswith(
            "10:00 PM to 2:00 AM, every Friday, only in June and July: All, "))
        self.assertIn("every day, only from December 1st to January 2nd: ", words.entry(dict(r, **{"from": "12-01", "to": "01-02"})))
        self.assertIn(": All, a playlist every 6 hours, from 2", words.entry(dict(r, every=6)))
        now = datetime.datetime(2027, 1, 2, 13, 20)         # a Saturday
        self.assertEqual(words.next_entry([dict(r, every=6)], now), "Next: All, today at 6:00 PM.")
        xmas = dict(r, name="Christmas", **{"from": "12-20", "to": "01-02"})
        for some, wanted in (
                ([r], "Next: All, today at 2:00 PM."),
                ([r, xmas], "Next: Christmas, today at 2:00 PM."),
                ([dict(r, minute=1320, until=120, days=[4])], "Next: All, on Friday at 10:00 PM."),
                ([dict(r, minute=720, until=840)], "Next: All, tomorrow at 12:00 PM."),
                ([dict(r, months=[7])], "Next: All, on Thursday July 1st at 12:00 AM."),
                ([dict(r, months=[2], **{"from": "02-29", "to": "02-29"})], "Next: All, on Tuesday February 29th, 2028 at 12:00 AM.")):
            self.assertEqual(words.next_entry(some, now), wanted)
        # In the middle of a night that began the day before.
        self.assertEqual(words.next_entry([dict(r, minute=1320, until=120, days=[4])], datetime.datetime(2027, 1, 2, 0, 30)),
                         "Next: All, today at 1:00 AM.")

    def test_every_note_has_words(self):
        self.assertEqual(words.note({"what": "folders-changed", "entry": "Station", "count": 2, "gone": 1})[1],
                         "Station: 2 new songs in the folders, 1 song gone.")
        self.assertEqual(words.note({"what": "folders-changed", "entry": "Station", "gone": 3})[1], "Station: 3 songs gone.")
        self.assertEqual(words.note({"what": "generating", "of": 24})[1], "Generating playlists. 24 to make.")
        self.assertEqual(words.note({"what": "generating", "count": 5, "of": 24})[1], "Generating playlists. 5 of 24 are ready.")
        self.assertIn("24 playlists generated. The schedule is ready until S", words.note(
            {"what": "generated", "count": 24, "at": "2027-01-02T13:00:00Z"})[1])
        n = {"what": "generated", "count": 24, "at": "2027-01-02T13:00:00Z"}
        self.assertTrue(words.note(n)[1].endswith(" No errors."))
        self.assertTrue(words.note(dict(n, bad=5, names=["a", "b", "c"]))[1].endswith(
            " 5 songs could not be loaded: a, b, c and 2 more."))
        n = {"what": "loading", "entry": "R", "file": "Saturday January 2nd, 2027 1:00 PM"}
        self.assertEqual(words.note(n)[1], "Loading the playlist Saturday January 2nd, 2027 1:00 PM.")
        self.assertEqual(words.note(dict(n, count=16, of=90))[1], "Loading the playlist. 16 of 90 songs are ready.")
        self.assertEqual(words.note(dict(n, what="load-failed", why="missing", bad=1, names=["a"]))[1],
                         "Nothing of the playlist Saturday January 2nd, 2027 1:00 PM could be loaded. The file is not there. "
                         "1 song could not be loaded: a. It is tried again for 2 minutes.")
        self.assertIn("There are no songs in it. What is in", words.note(dict(n, what="schedule-stopped", why="no-songs"))[1])
        self.assertEqual(words.note(dict(n, what="scheduled", count=3, seconds=600))[1],
                         "From the schedule: R, 3 songs, 10 minutes. No errors.")
        self.assertIn("could not be written", words.note({"what": "not-generated", "why": "disk full"})[1])
        n = {"what": "scheduled", "entry": "Morning", "count": 3, "seconds": 600}
        self.assertEqual(words.note(n)[1], "From the schedule: Morning, 3 songs, 10 minutes.")
        self.assertIn("Space starts it.", words.note(dict(n, why="waits"))[1])
        self.assertIn("Morning", words.note(dict(n, what="schedule-empty"))[1])
        self.assertIn("missed Morning", words.note(dict(n, what="schedule-missed", at="2027-01-01T06:30:00Z"))[1])
        self.assertIn("schedule.json.unreadable-1", words.note({"what": "unreadable-schedule",
                                                                "why": "/a/schedule.json.unreadable-1"})[1])


class Pasting(unittest.TestCase):
    def test_addresses(self):
        path = "/tmp/Café & 100% #1?.mp3"
        self.assertEqual(clipboard.paths_of([clipboard.address(path), "http://x/y.mp3", "", "file:///a%20b"]),
                         [path, "/a b"])

    def test_text(self):
        with tempfile.TemporaryDirectory() as d:
            one, two = os.path.join(d, "one song.mp3"), os.path.join(d, "two.mp3")
            for p in (one, two):
                open(p, "w").close()
            self.assertEqual(clipboard.paths_in_text(f'"{one}"\r\n{two}\r\n'), [one, two])
            self.assertEqual(clipboard.paths_in_text(clipboard.address(one)), [one])
            self.assertEqual(clipboard.paths_in_text(f"{one}\nsomething else"), [])
        self.assertEqual(clipboard.paths_in_text("just some words"), [])
        self.assertEqual(clipboard.paths_in_text(""), [])


if __name__ == "__main__":
    unittest.main()
