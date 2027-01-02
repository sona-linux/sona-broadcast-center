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

    def test_every_note_has_words(self):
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
