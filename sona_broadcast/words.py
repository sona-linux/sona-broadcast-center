"""The words for everything the sound part tells, and for times and lengths.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import datetime
import os
import re
import time


def clock(seconds):
    """A length as players show it: 0:08, 3:51, 1:02:03."""
    s = max(int(seconds + 0.5), 0)
    if s >= 3600:
        return f"{s // 3600}:{s // 60 % 60:02}:{s % 60:02}"
    return f"{s // 60}:{s % 60:02}"


def count(n, thing):
    return f"{n} {thing}" + ("" if n == 1 else "s")


def left(seconds):
    """The time that is left, short enough to be heard in a show."""
    s = max(int(seconds + 0.5), 0)
    return count(s, "second") if s < 60 else clock(s)


def length(seconds):
    """A longer time in words: 45 minutes, 1 hour 5 minutes."""
    s = max(int(seconds + 0.5), 0)
    if s < 60:
        return count(s, "second")
    if s < 600 and s % 60:
        return f"{count(s // 60, 'minute')} {count(s % 60, 'second')}"
    minutes = (s + 30) // 60
    if minutes < 60:
        return count(minutes, "minute")
    return count(minutes // 60, "hour") + (f" {count(minutes % 60, 'minute')}" if minutes % 60 else "")


def time_of_day(when=None):
    """9:52 PM, or 21:52 where people write it like that."""
    return _shown(time.localtime(when))


def _shown(t):
    return time.strftime("%-I:%M %p" if time.strftime("%p", t) else "%H:%M", t)


def minute(n):
    """A minute of the day, 0 to 1439, as a time: 6:30 PM. The schedule always
    has the 12 hour clock, whatever the computer is set to."""
    return f"{n // 60 % 12 or 12}:{n % 60:02} {'PM' if n // 60 % 24 >= 12 else 'AM'}"


def minute_of(typed):
    """The minute of the day that somebody typed, or None: 6:30 PM, 6pm, 18:30, 1830, noon."""
    typed = typed.strip().casefold()
    if typed in ("noon", "midnight"):
        return 720 if typed == "noon" else 0
    m = re.fullmatch(r"(\d{1,2})(?:[:.]?(\d\d))?\s*(?:([ap])\.?m?\.?)?", typed)
    if not m:
        return None
    hour, minutes = int(m[1]), int(m[2] or 0)
    if m[3]:
        if not 1 <= hour <= 12:
            return None
        hour = hour % 12 + (12 if m[3] == "p" else 0)
    return hour * 60 + minutes if hour < 24 and minutes < 60 else None


DAYS = ("Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday")


def days(some):
    """The days of the week of an entry, 0 is Monday."""
    known = {tuple(range(7)): "every day", tuple(range(5)): "Monday to Friday", (5, 6): "Saturday and Sunday"}
    if tuple(some) in known:
        return known[tuple(some)]
    return "every " + both([DAYS[d] for d in some])


MONTHS = ("January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November",
          "December")


def nth(n):
    """1st, 2nd, 3rd, 4th."""
    return f"{n}{'th' if n // 10 == 1 else {1: 'st', 2: 'nd', 3: 'rd'}.get(n % 10, 'th')}"


def date(text):
    """A date of every year, 12-01, as people say it."""
    month, day = text.split("-")
    return f"{MONTHS[int(month) - 1]} {nth(int(day))}"


def date_of(typed):
    """What somebody typed as a date of every year, as 12-01, or None: December 1, Dec 1st, 1 December, 12/1."""
    typed = typed.strip().casefold()
    m = re.fullmatch(r"(\d{1,2})[/-](\d{1,2})", typed)
    if m:
        month, day = int(m[1]), int(m[2])
    else:
        m = re.fullmatch(r"([a-z]{3,})\.? (\d{1,2})(?:st|nd|rd|th)?", typed)
        name, day = (m[1], int(m[2])) if m else ("", 0)
        if not m:
            m = re.fullmatch(r"(\d{1,2})(?:st|nd|rd|th)?\.? (?:of )?([a-z]{3,})\.?", typed)
            name, day = (m[2], int(m[1])) if m else ("", 0)
        month = next((n for n, full in enumerate(MONTHS, 1) if name and full.casefold().startswith(name)), 0)
    try:
        return datetime.date(2028, month, day).strftime("%m-%d")      # a year with a February 29
    except ValueError:
        return None


def season(e):
    """When in the year an entry plays, or "" for always."""
    some = []
    if e.get("months"):
        some.append("only in " + both([MONTHS[m - 1] for m in e["months"]]))
    if e.get("from"):
        some.append(f"only from {date(e['from'])} to {date(e['to'])}")
    return ", ".join(some)


def hours(e):
    """The hours of a rotation."""
    begin, until = e["minute"], e.get("until", 0)
    if begin == until:
        return "All day" if not begin else f"24 hours from {minute(begin)}"
    return f"{minute(begin)} to {minute(until)}"


def every(e):
    """For how many hours a playlist of a rotation is."""
    return max(e.get("every") or 1, 1)


def entry(e):
    """A line of the schedule. The time comes first: that is what one looks for."""
    n = len(e["paths"])
    each = e["take"] == "hours"
    what = {"all": "everything", "one": f"one of {n} in turn", "songs": f"{count(e['count'], 'song')} each time",
            "hours": ("a playlist for each hour" if every(e) == 1 else f"a playlist every {every(e)} hours") + (f", from {n} in turn" if n > 1 else "")}[e["take"]]
    start = {"after": "after the song that is playing", "now": "at once", "end": "at the end of the running order"}[e["start"]]
    year = season(e)
    return (f"{'' if e['on'] else 'Off: '}{hours(e) if each else minute(e['minute'])}, {days(e['days'])}"
            f"{', ' + year if year else ''}: {e['name']}, {what}{', mixed' if e['mix'] else ''}, {start}")


def _plays_on(e, day):
    if day.weekday() not in e["days"] or e.get("months") and day.month not in e["months"]:
        return False
    d, begin, end = day.strftime("%m-%d"), e.get("from"), e.get("to")
    return not begin or (begin <= d <= end if begin <= end else d >= begin or d <= end)


def _next(e, now):
    """The next moment at which an entry begins, or a new playlist of a rotation."""
    many = ((e.get("until", 0) - e["minute"]) // 60 - 1) % 24 + 1 if e["take"] == "hours" else 1
    for ahead in range(-1, 4 * 366):       # A February 29 can be far away.
        day = now.date() + datetime.timedelta(ahead)
        if _plays_on(e, day):
            first = datetime.datetime.combine(day, datetime.time(e["minute"] // 60, e["minute"] % 60))
            for n in range(0, many, every(e)):
                if first + datetime.timedelta(hours=n) > now:
                    return first + datetime.timedelta(hours=n)
    return None


def next_entry(schedule, now=None):
    """What the schedule plays next, as a sentence, or ""."""
    now = now or datetime.datetime.now()
    some = [(at, not season(e), len(e["days"]), n, e) for n, e in enumerate(schedule) if e["on"] for at in [_next(e, now)] if at]
    if not some:
        return ""
    at, *_rest, e = min(some)
    ahead = (at.date() - now.date()).days
    day = {0: "today", 1: "tomorrow", 7: f"next {DAYS[at.weekday()]}"}.get(ahead, "on " + DAYS[at.weekday()])
    if ahead > 7:
        day += f" {MONTHS[at.month - 1]} {nth(at.day)}" + (f", {at.year}" if at.year != now.year else "")
    return f"Next: {e['name']}, {day} at {minute(at.hour * 60 + at.minute)}."


def when(stamp):
    """The moment in what the sound part writes: 2026-12-26T20:05:09.123456789-06:00."""
    head, _dot, tail = stamp.partition(".")
    zone = tail.lstrip("0123456789") if tail else ""
    return datetime.datetime.fromisoformat((head + zone).replace("Z", "+00:00")).timestamp()


def key_name(key):
    """The key of a jingle, 1 to 24."""
    return f"F{key}" if key <= 12 else f"Control+F{key - 12}"


def name(track):
    """A song as people talk about it."""
    if not track:
        return "nothing"
    return f"{track['title']} by {track['artist']}" if track.get("artist") else track["title"]


def facts(track):
    """A song in a list: title, artist, length."""
    some = [track["title"], track.get("artist"), clock(track["length"]) if track.get("length") else ""]
    return ", ".join(s for s in some if s)


def line(entry, following):
    """A line of the running order. What has to be known first comes first."""
    words = facts(entry)
    if not is_song(entry):
        return "Next: " + words if following else words + ", done" if entry.get("state") == "played" else words
    if entry.get("state") == "air":
        return "Playing: " + words
    if entry.get("missing"):
        return ("Next, but missing: " if following else "Missing: ") + words
    if following:
        return "Next: " + words
    if entry.get("state") == "played":
        return "Played: " + words + (f", at {time_of_day(when(entry['at']))}" if entry.get("at") else "")
    return words


def is_song(entry):
    """Not so are a talk break, and a place where a recording starts."""
    return bool(entry["path"]) and not entry.get("record")


def songs(tracks):
    """One song by its name, several by their number."""
    return name(tracks[0]) if len(tracks) == 1 else count(len(tracks), "song")


def files(names):
    """Some names of files, and how many more there are."""
    return ", ".join(names[:3]) + (f", and {len(names) - 3} more" if len(names) > 3 else "")


def added(answer, after=None, song=None):
    """What came into the running order, and what did not."""
    if answer.get("ok"):
        n = answer["added"]
        words = f"Added: {name(song)}" if n == 1 and song else f"Added {count(n, 'song')}, {length(answer['seconds'])}"
        words += ". It is next." if answer.get("next") and n == 1 else ". They are next." if answer.get("next") else (
            f", after {after['title']}." if after else ".")
    else:
        words = why(answer.get("why"))
    bad = answer.get("bad")
    if bad:
        words += f" Not usable: {files(bad)}."
    return words


def reading(far):
    """How far it is while files are added."""
    if far.get("of"):
        return f"Reading the files. {far.get('count', 0)} of {far['of']} are ready."
    return f"Scanning. {count(far.get('songs', 0), 'song')} found so far."


def scanned(paths, n):
    """What came into the list of an entry, and how many songs are in it."""
    what = os.path.basename(paths[0]) or paths[0]
    if os.path.isdir(paths[0]):
        what = f"the folder {what}"
    else:
        what = os.path.splitext(what)[0]
    if len(paths) > 1:
        what = f"{len(paths)} files or folders"
    if not n:
        return f"Added: {what}. There is no song in {'it' if len(paths) == 1 else 'them'} now."
    if len(paths) == 1 and n == 1 and not os.path.isdir(paths[0]):
        return f"Added: {what}."
    return f"Added: {what}, {count(n, 'song')}."


def jingle(key, entry, playing=False):
    """A line of the jingles."""
    if entry is None:
        return f"{key_name(key)}: empty"
    return f"{key_name(key)}: " + ("missing: " if entry.get("missing") else "") + facts(entry) + (
        ", playing" if playing else "")


OUTPUTS = {"monitor": "what you hear the show on", "cue": "what you listen ahead on",
           "program": "what the show is also sent to"}

WHY = {
    "end": "Nothing follows in the running order.",
    "left-out": "Nothing that follows can be played.",
    "quiet": "Nothing is playing.",
    "gone": "That line is not there any more.",
    "on-air": "It is playing. Control+Backspace stops it.",
    "edge": "It can't go further.",
    "nothing-found": "There was no song in it.",
    "nothing": "There is nothing to undo.",
    "empty": "Nothing is on that key. Control+Enter puts a sound on it.",
    "too-many": "That is too much. A running order can have 2000 songs.",
    "missing": "The file is not there.",
    "permission": "You may not open that file.",
    "no-sound": "There is no sound in that file.",
    "no-microphone": "There is no microphone.",
    "no-station": "No station is set up yet.",
    "no-station-used": "No station is checked. Control+Shift+B opens your stations, and Space there checks one.",
    "no-password": "The password of the station is missing. Control+Shift+B opens your stations.",
    "gone-station": "That station is not there any more.",
    "login": "The station refused the user name or the password.",
    "mount-busy": "Somebody else, or your last connection, is still on the air there.",
    "no-mount": "The station does not know that mount point.",
    "not-icecast": "What answers there is no Icecast station.",
    "no-answer": "The station does not answer at that address and port.",
    "no-server-name": "The station's address was not found. Is the internet there?",
    "no-network": "There is no connection to the internet.",
    "too-slow": "The station did not answer in time.",
    "encryption": "The encrypted connection did not work.",
    "closed": "The connection was cut.",
    "encoder": "The sound could not be made ready for the station.",
    "talk-break": "That is a talk break. There is nothing to hear in it.",
    "record-here": "A recording starts there. Enter changes its name and its folder.",
    "record-stops-here": "The recording stops there. Delete takes that place out.",
    "recording": "It is being recorded already.",
    "not-recording": "Nothing is being recorded.",
    "record-folder": "Nothing can be written in the folder for recordings. Control+Comma, the settings, can choose "
                     "another one.",
    "disk-full": "The disk is full.",
    "recorder": "The recorder stopped.",
    "gone-entry": "That entry of the schedule is not there any more.",
    "no-days": "No day is chosen.",
    "bad-dates": "The dates are not right.",
    "no-songs": "There are no songs in it.",
    "no-paths": "There is nothing to play in it yet.",
    "own-sound": "The computer uses its own sound as its microphone. Choose your microphone in the settings, "
                 "Control+Comma.",
}

UNDONE = {"add": "Adding is undone.", "open": "Opening is undone.", "remove": "Removing is undone.",
          "clear": "The running order is back.", "move": "Moving is undone.",
          "schedule": "What the schedule added is taken out.",
          "schedule-off": "The songs of the schedule are back."}


def why(reason):
    """Why something was refused, as a sentence."""
    known = WHY.get(reason)
    if known:
        return known
    return (reason or "It did not work")[:1].upper() + (reason or "It did not work")[1:].rstrip(".") + "."


def stream(s):
    """Whether listeners hear the show, as a sentence."""
    some = s.get("stations") or []
    there = [one["station"] for one in some if one["state"] == "on"]
    if there:
        out = f"You are on the air at {both(there)}."
        for one in some:
            if one["state"] == "connecting":
                out += f" {one['station']} is being connected."
            elif one["state"] == "retrying":
                out += f" {one['station']} is NOT connected, and is tried again. {why(one.get('why'))}"
        return out
    if s["state"] == "connecting":
        return "Connecting. You are not on the air yet."
    if s["state"] == "retrying":
        return f"You are OFF the air, and it is tried again. {why(next((o.get('why') for o in some if o.get('why')), None))}"
    return "You are not on the air."


def recorded(n):
    """What is said about a recording, by what happened."""
    what = n["what"]
    name = os.path.splitext(os.path.basename(n.get("file", "")))[0]
    if what == "recording":
        return f"Recording {name}." if n.get("why") == "place" else "Recording."
    if what == "record-not-begun":
        return (f"The recording {n.get('file', '')}".rstrip() + f" did NOT start. " +
                ("Nothing can be written in its folder. Enter on its place in the running order chooses another one."
                 if n.get("why") == "record-folder" else why(n.get("why"))) +
                (" The recording from before goes on." if n.get("still") else ""))
    if what == "recorded":
        return (f"Recorded {length(n.get('seconds', 0))}. It is called {name}, in the folder "
                f"{os.path.basename(os.path.dirname(n['file']))}." + (
                    f" Its cue sheet has {count(n['count'], 'title')}." if n.get("count") else ""))
    if what == "record-gaps":
        return "The disk is too slow. Some of the sound is missing in the recording."
    return f"It is NOT recorded{' any more' if name else ''}. {why(n.get('why'))}" + (
        f" What was recorded until then is in {name}." if name else "")


def both(names):
    """Names one after the other, as in a sentence."""
    return " and ".join(filter(None, (", ".join(names[:-1]), names[-1])))


def schedule_air(answer):
    """Where the schedule goes on the air by itself, after "The schedule is on."."""
    new, before = answer.get("connecting") or [], answer.get("connected") or []
    return (f" It is being connected to {both(new)}." if new else "") + (f" You are on the air at {both(before)} already."
                                                                      if before else "")


def called(station):
    """What the person calls it, or else what listeners see, or its address."""
    return station.get("label") or station["name"] or station["host"]


def station(s, state):
    """A line in the list of stations. state is what stream() has of it, or None."""
    now = {"on": ", on the air now", "connecting": ", being connected", "retrying": ", NOT connected, it is tried again"}
    return (f"{called(s)}{now[state] if state else ''}. "
            f"{s['host']}, port {s['port']}, {s['mount']}")


def errors(n):
    """How many songs could not be read, and the names of some."""
    bad, names = n.get("bad", 0), n.get("names") or []
    if not bad:
        return "No errors."
    more = f" and {bad - len(names)} more" if bad > len(names) else ""
    return f"{count(bad, 'song')} could not be loaded: {', '.join(names)}{more}."


def note(n, automatic=True):
    """What happened, as (the words for the messages, the words to say). What
    is said is shorter, and "" when it is only written down."""
    what, track, following = n["what"], n.get("track"), n.get("next")
    song = name(track)
    if what == "started":
        return f"Playing: {facts(track)}.", facts(track)
    if what == "finished":
        if following:
            return (f"{song} is over. Automatic is off: Space plays {name(following)}.",) * 2 if not automatic else (
                f"{song} is over.", "")
        return (f"{song} is over, and nothing follows.",) * 2
    if what == "talk-break":
        return ("Talk break. " + (f"Then {name(following)}." if following else "Nothing follows."),) * 2
    if what == "left-out":
        return (f"{song} was left out. {why(n.get('why'))}",) * 2
    if what == "next-missing":
        return (f"The next song is missing: {song}. {WHY['missing']}",) * 2
    if what == "ends-soon":
        then = f", then {following['title']}" if automatic and following else ", and nothing follows" \
            if not following else ""
        words = f"{left(n.get('seconds', 0))} left{then}."
        return words, words
    if what == "quiet":
        return ("Nothing is playing" + (f". Space plays {name(following)}." if following else "."),) * 2
    if what.startswith("stream-"):
        because, at = why(n.get("why")), n.get("station", "your station")
        if n.get("still"):      # Another station has the show.
            return ({"stream-on": f"You are on the air at {at} too.",
                     "stream-back": f"{at} has your show again.",
                     "stream-failed": f"{at} does not have your show yet. {because} It is tried again.",
                     "stream-lost": f"{at} lost your show. {because} It is tried again. You are still on the air elsewhere.",
                     "stream-still": f"{at} still does not have your show. {because} It is tried again.",
                     "stream-refused": f"{at} does not get your show. {because}"}[what],) * 2
        return ({"stream-on": f"You are on the air at {at}.",
                 "stream-back": f"You are back on the air at {at}.",
                 "stream-failed": f"Not on the air at {at} yet. {because} It is tried again.",
                 "stream-lost": f"You are off the air. {because} It is tried again. Your show goes on here.",
                 "stream-still": f"Still off the air. {because} It is tried again.",
                 "stream-refused": f"Not on the air at {at}. {because} Control+Shift+B opens your stations.",
                 "stream-losing": f"The internet is too slow. Listeners of {at} are missing some of the sound."}[what],) * 2
    if what.startswith("record"):
        return (recorded(n),) * 2
    if what == "part":
        return f"Now: {song}.", song
    if what == "no-cue":
        return (f"The cue sheet of {song} was not found, so its songs are not named.",) * 2
    if what == "cue-failed":
        return ("The cue sheet of the recording could not be written. The recording itself goes on.",) * 2
    if what == "scheduled":
        words = f"From the schedule: {n['entry']}, {count(n['count'], 'song')}, {length(n.get('seconds', 0))}."
        if n.get("file") or n.get("bad"):
            words += " " + errors(n)
        return (words + (" Space starts it." if n.get("why") == "waits" else ""),) * 2
    if what == "folders-changed":
        new, gone = n.get("count", 0), n.get("gone", 0)
        parts = ([f"{count(new, 'new song')} in the folders"] if new else []) + ([f"{count(gone, 'song')} gone"] if gone else [])
        return (f"{n['entry']}: {', '.join(parts)}.",) * 2
    if what == "scanning":
        return (f"Scanning the folders of {n['entry']}. {count(n.get('count', 0), 'song')} found so far.",) * 2
    if what == "generating":
        read = f" {count(n['songs'], 'song')} read so far." if n.get("songs") else ""
        return (f"Generating playlists. {n.get('count', 0)} of {n['of']} are ready.{read}" if n.get("count") or read else
                f"Generating playlists. {n['of']} to make.",) * 2
    if what == "generated":
        at = datetime.datetime.fromtimestamp(when(n["at"]))
        return (f"{count(n['count'], 'playlist')} generated. The schedule is ready until {DAYS[at.weekday()]} at "
                f"{minute(at.hour * 60 + at.minute)}. {errors(n)}",) * 2
    if what == "loading":
        return (f"Loading the playlist. {n['count']} of {n['of']} songs are ready." if n.get("count") else
                f"Loading the playlist {n['file']}.",) * 2
    if what == "load-failed":
        return (f"Nothing of the playlist {n['file']} could be loaded. {why(n.get('why'))} {errors(n) + ' ' if n.get('bad') else ''}"
                "It is tried again for 2 minutes.",) * 2
    if what == "schedule-stopped":
        return (f"The schedule is switched off now, because nothing of the playlist {n['file']} of {n['entry']} could be "
                f"loaded. {why(n.get('why'))} {errors(n) + ' ' if n.get('bad') else ''}What is in the running order plays on. "
                "When it is put right, Control+Shift+D switches the schedule on again.",) * 2
    if what == "not-generated":
        return (f"The playlists could not be written. {why(n.get('why'))} It is tried again in an hour.",) * 2
    if what == "schedule-empty":
        return (f"The schedule found nothing to play in {n['entry']}." + (f" {why(n['why'])}" if n.get("why") else ""),) * 2
    if what == "schedule-missed":
        at = time.localtime(when(n["at"]))
        return (f"The schedule missed {n['entry']}, at {minute(at.tm_hour * 60 + at.tm_min)}: the computer slept, or its clock "
                "was set.",) * 2
    if what == "unreadable-schedule":
        return (f"The schedule could not be read. The old file is now {os.path.basename(n.get('why', ''))}.",) * 2
    if what == "listen-over":
        return "", ""
    if what == "mic-again":
        return ("The microphone was gone for a moment. It is open again.",) * 2
    if what == "mic-lost":
        return ("No sound comes from the microphone any more. It is closed now.",) * 2
    if what == "mic-alone":
        return ("The microphone was closed, because this window was gone.",) * 2
    if what == "mic-silent":
        return ("The microphone is open, but only silence comes from it. Is it switched off?",) * 2
    if what == "mic-long":
        return (f"The microphone has been open for {length(n.get('seconds', 0))}.",) * 2
    if what in ("output-lost", "output-back"):
        place = OUTPUTS.get(n.get("output"), "a sound device")
        if what == "output-back":
            return (f"{place[:1].upper()}{place[1:]} is back.",) * 2
        return (f"{place[:1].upper()}{place[1:]} is gone. The show goes on, and it is tried again.",) * 2
    if what == "not-saved":
        return (f"The running order or the settings could not be saved. {why(n.get('why'))}",) * 2
    if what == "unreadable-settings":
        where = n.get("why", "")
        return (f"The settings or the running order could not be read. The old file is now {os.path.basename(where)}.",) * 2
    return what, what
