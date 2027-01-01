"""The engine with a real sound system: who hears what, how soon, and what
happens when a device goes away in the middle of a show.

    tests/private.sh python3 tests/sound_test.py ENGINE PART

The parts can run at the same time: show, busy, devices, no-microphone,
restart, station, media. Songs, jingles, the voice and the screen reader are tones, so that a
recording tells who was heard."""

import json
import os
import signal
import subprocess
import sys

from rig import (RATE, Engine, Heard, Sound, Station, check, finish, out, proved_private, song, start, wait_for)

VOICE, ONE, TWO, THREE, JINGLE, MEDIA, READER = 250, 400, 600, 800, 1000, 1500, 2500
TONES = (VOICE, ONE, TWO, THREE, JINGLE, MEDIA, READER)


def settings(**some):
    os.makedirs("/tmp/home/config/sona-broadcast", exist_ok=True)
    with open("/tmp/home/config/sona-broadcast/settings.json", "w") as f:
        json.dump(some, f)


class Tape:
    """A recording that runs, and the moment it has reached."""

    def __init__(self, sound, name):
        self.name = name
        self.path = sound.record(name)

    def now(self):
        return os.path.getsize(self.path) / 8 / RATE

    def heard(self):
        return Heard(self.path, TONES)


def about(value, wanted, by):
    return abs(value - wanted) <= by


def show(program):
    """A short show, with all that can sound at once."""
    s = Sound(("speakers", "headset", "air"))
    s.tone("mic_in", VOICE)
    s.tone("speakers", READER)
    songs = [song("one.flac", ONE, 5), song("two.mp3", TWO, 5), song("three.ogg", THREE, 5, silence=2)]
    settings(also_to="air", listen_on="headset", jingles={"1": song("jingle.wav", JINGLE, 1, sides=1)})
    air, speakers, headset = Tape(s, "air"), Tape(s, "speakers"), Tape(s, "headset")
    e = Engine(program)
    e.start()
    e.ask("add", paths=songs)
    at = {"next": air.now()}
    e.ask("next")
    e.wait(1.5)
    at["jingle"] = air.now()
    e.ask("jingle", key=1)
    e.wait(1.5)
    third = e.ask("hello")["order"]["lines"][2]["id"]
    e.ask("listen", line=third)
    e.wait(1)
    e.ask("listen-stop")
    e.wait(2)
    at["open"] = air.now()
    e.ask("microphone", on=True)
    e.wait(2)
    at["closed"] = air.now()
    e.ask("microphone", on=False)
    done = e.note("finished", 15)
    e.wait(0.5)
    check(done and done["track"]["title"] == "three", "the show ends after the last song", done)
    h = air.heard()
    began = h.when(ONE)[0][0]
    check(began - at["next"] < 0.25, "a song is on the air at once", began - at["next"])
    for tone, wanted in ((ONE, 0), (TWO, 5), (THREE, 10)):
        parts = h.when(tone)
        check(len(parts) == 1 and about(parts[0][0], began + wanted, 0.06) and about(parts[0][1], began + wanted + 5, 0.06),
              f"song {wanted // 5 + 1} is on the air whole, right after the one before", parts)
    check(not h.quiet(began + 0.1, began + 14.9), "there is no gap in the show", h.quiet(began + 0.1, began + 14.9))
    ring = h.when(JINGLE)
    check(len(ring) == 1 and 0 < ring[0][0] - at["jingle"] < 0.2 and about(ring[0][1] - ring[0][0], 1, 0.06),
          "a jingle is heard at once, and whole", (ring, at))
    voice = h.when(VOICE)
    print("the microphone opens in", voice and round(voice[0][0] - at["open"], 2), "seconds")
    check(len(voice) == 1 and 0 < voice[0][0] - at["open"] < 0.4 and -0.1 < voice[0][1] - at["closed"] < 0.3,
          "the voice is on the air while the microphone is open", (voice, at))
    under = h.level(TWO, voice[0][0] + 0.8, voice[0][1] - 0.3) if voice else 0
    check(about(under, 0.025, 0.004), "the music is lower under the voice", under)
    check(about(h.level(ONE, began + 0.5, began + 1.2), 0.1, 0.01), "a song is as loud as its file")
    check(not h.when(READER), "the screen reader is not on the air", h.when(READER))
    h = speakers.heard()
    check(h.when(ONE) and h.when(TWO) and h.when(THREE) and h.when(JINGLE), "the person hears the show")
    check(not h.when(VOICE), "but not their own voice", h.when(VOICE))
    check(len(h.when(READER)) == 1, "and the screen reader all the time", h.when(READER))
    h = headset.heard()
    ahead = h.when(THREE)
    check(len(ahead) == 1 and about(ahead[0][1] - ahead[0][0], 1, 0.15), "listening ahead is in the headset", ahead)
    check(not (h.when(ONE) or h.when(TWO) or h.when(JINGLE)), "and nothing else is")


def busy(program):
    """The same on a computer that has too much to do."""
    os.sched_setaffinity(0, sorted(os.sched_getaffinity(0))[:2])     # so the rest of the computer does not feel it
    s = Sound(("speakers", "air"))
    settings(also_to="air", jingles={"1": song("jingle.wav", JINGLE, 0.5)})
    air, speakers = Tape(s, "air"), Tape(s, "speakers")
    e = Engine(program)
    e.start()
    e.ask("add", paths=[song("one.flac", ONE, 40)])
    e.ask("next")
    e.wait(1)
    load = [start(sys.executable, "-c", "while True: pass") for _ in range(6)]
    e.wait(1)
    pressed = []
    for i in range(8):
        pressed.append(air.now())
        e.ask("jingle", key=1)
        e.wait(1 + i * 0.0137)
    e.wait(6)
    end = air.now()
    for p in load:
        p.kill()
    h = air.heard()
    late = [round(a - t, 2) for (a, _b), t in zip(h.when(JINGLE), pressed)]
    check(len(late) == 8 and max(late) < 0.2, "jingles are still heard at once", late)
    for tape in (air, speakers):
        gaps = tape.heard().quiet(0.5, end - 0.3, 0.03)
        check(not gaps, f"there is no gap ({tape.name})", gaps)


def devices(program):
    """Devices that go away and come back."""
    s = Sound(("speakers", "headset", "air"))
    settings(also_to="air", hear_on="headset")
    air, speakers = Tape(s, "air"), Tape(s, "speakers")
    e = Engine(program)
    e.start()
    e.ask("add", paths=[song("one.flac", ONE, 60)])
    e.ask("next")
    e.wait(1.5)
    begin = speakers.now()
    s.unplug("air")
    lost = e.note("output-lost", 4)
    check(lost and lost["output"] == "program", "it is said when the way to the listeners is gone", lost)
    e.wait(3)
    h = speakers.heard()
    check(not h.when(ONE), "what is for the listeners does not go to the speakers instead", h.when(ONE))
    s.plug_in("air")
    air = Tape(s, "air")
    back = e.note("output-back", 20)
    check(back and back["output"] == "program", "it is said when it is back", back)
    e.wait(1)
    check(air.heard().when(ONE), "and the listeners hear the show again")
    # The person's own headset: then the show comes from the speakers.
    begin = speakers.now()
    s.unplug("headset")
    e.wait(4)
    h = speakers.heard()
    check(h.level(ONE, begin + 2, begin + 3.9) > 0.05, "without their headset the person hears the show from the speakers",
          h.when(ONE))
    # One that was never there.
    e.ask("set", settings={"also_to": "nowhere"})
    lost = e.note("output-lost", 4)
    check(lost and lost["output"] == "program", "it is said when an output does not exist", lost)
    begin = speakers.now()
    e.wait(1.5)
    level = speakers.heard().level(ONE, begin + 0.3, begin + 1.3)
    check(about(level, 0.1, 0.02), "and the show is not heard twice", level)
    # A card that hangs.
    e.ask("set", settings={"also_to": "air"})
    e.wait(1.5)
    pids = [int(p) for p in os.listdir("/proc") if p.isdigit() and b"program" in read(f"/proc/{p}/cmdline")
            and b"--playback" in read(f"/proc/{p}/cmdline")]
    check(len(pids) == 1, "there is one way to the listeners", pids)
    begin = speakers.now()
    os.kill(pids[0], signal.SIGSTOP)
    e.wait(3)
    os.kill(pids[0], signal.SIGCONT)
    e.wait(1)
    gaps = speakers.heard().quiet(begin, begin + 3.5, 0.03)
    check(sum(b - a for a, b in gaps) < 0.7, "the show goes on when a card hangs", gaps)


def read(path):
    try:
        with open(path, "rb") as f:
            return f.read()
    except OSError:
        return b""


def no_microphone(program):
    """A computer without a microphone must not send its own sound instead."""
    s = Sound(("speakers", "air"), microphone=False)
    s.tone("speakers", READER)
    settings(also_to="air")
    air = Tape(s, "air")
    e = Engine(program)
    e.start()
    e.ask("add", paths=[song("one.flac", ONE, 20)])
    e.ask("next")
    e.wait(1)
    answer = e.ask("microphone", on=True)
    check(answer.get("why") == "no-microphone", "it is said that there is no microphone", answer)
    e.wait(1)
    h = air.heard()
    check(not h.when(READER, 0.002), "the screen reader is not on the air", h.when(READER, 0.002))
    check(h.when(ONE), "the show goes on")
    # One that is chosen and goes away.
    s.plug_in("mic_in")
    s.make_microphone()
    s.tone("mic_in", VOICE)
    e.ask("set", settings={"microphone": "mic"})
    e.ask("microphone", on=False)
    e.wait(0.5)
    e.told.clear()
    check(e.ask("microphone", on=True)["ok"], "a microphone that was plugged in can be opened")
    e.wait(1.5)
    begin = air.now()
    h = air.heard()
    check(h.level(VOICE, begin - 0.8, begin - 0.1) > 0.05, "and is heard", h.when(VOICE))
    s.remove_microphone()
    check(e.note("mic-lost", 5), "it is said when the microphone is gone", e.told)
    # The computer's own choice, which goes away too.
    s.plug_in("mic_in")
    s.make_microphone()
    s.tone("mic_in", VOICE)
    e.ask("set", settings={"microphone": ""})
    e.ask("microphone", on=True)
    e.wait(1.5)
    now = air.now()
    check(air.heard().level(VOICE, now - 0.8, now - 0.1) > 0.05, "the computer's own choice is heard")
    s.remove_microphone()   # Now PipeWire records the speakers, if asked for "a microphone".
    check(e.note("mic-lost", 5), "and it is said when it is gone", e.told)
    e.wait(1.5)
    h = air.heard()
    check(not h.when(READER, 0.002), "and still the screen reader is not on the air", h.when(READER, 0.002))


def media(program):
    """What Sona Media Center plays goes on the air by itself, at its full level."""
    s = Sound(("speakers", "air"))
    s.tone("speakers", READER)
    s.tone("mic_in", VOICE)
    settings(also_to="air", fade=0.5)
    air = Tape(s, "air")
    e = Engine(program)
    e.start()
    e.ask("add", paths=[song("one.flac", ONE, 60), song("two.flac", TWO, 60)])
    e.ask("next")
    e.wait(1)
    answer = e.ask("media-center", on=True)
    check(answer.get("why") == "no-media-center", "it is said that Media Center is not open", answer)
    center = s.media_center()
    # The person has turned it down for themselves.
    def volume():
        some = json.loads(out("pactl", "-f", "json", "list", "sink-inputs") or "[]")
        return next((str(i["index"]) for i in some if i["properties"].get("node.name") == "sona-media-center.playback"), None)
    out("pactl", "set-sink-input-volume", wait_for(volume) or "", "20%")
    check(e.ask("media-center", on=True)["ok"], "Media Center goes on the air before it plays")
    e.wait(3)
    check(not e.note("media-lost", 0), "and stays there while it is silent", e.told)
    s.tone("sona-media-center", MEDIA)
    e.wait(1)
    speakers = Tape(s, "speakers")
    begin = air.now()
    e.wait(6)
    end = air.now()
    h = air.heard()
    print("the level on the air:", round(h.level(MEDIA, begin, end), 3))
    check(about(h.level(MEDIA, begin, end), 0.1, 0.01), "it is on the air at its full level", h.level(MEDIA, begin, end))
    check(not h.quiet(begin, end - 0.2), "without a gap", h.quiet(begin, end - 0.2))
    check(h.level(ONE, begin, end) < 0.002, "the song has gone", h.level(ONE, begin, end))
    own = speakers.heard().level(MEDIA, 1, 5)
    check(own < 0.02, "the person hears it once, as quiet as they made it", own)
    e.ask("microphone", on=True)
    e.wait(1.5)
    now = air.now()
    h = air.heard()
    check(h.level(VOICE, now - 0.8, now - 0.1) > 0.05 and about(h.level(MEDIA, now - 0.8, now - 0.1), 0.025, 0.006),
          "it is lower under the voice", (h.level(VOICE, now - 0.8, now - 0.1), h.level(MEDIA, now - 0.8, now - 0.1)))
    e.ask("microphone", on=False)
    e.wait(1)
    center.terminate()
    check(e.note("media-lost", 5), "it is said when Media Center is closed", e.told)
    e.wait(1.5)
    now = air.now()
    h = air.heard()
    check(not h.when(READER, 0.002), "the screen reader was never on the air", h.when(READER, 0.002))
    check(h.level(MEDIA, now - 0.8, now - 0.1) < 0.002, "and nothing of it is left")
    s.media_center()
    s.tone("sona-media-center", MEDIA)
    check(e.ask("media-center", on=True)["ok"], "it goes on the air again")
    e.wait(1.5)
    e.ask("next")
    e.wait(1.5)
    now = air.now()
    h = air.heard()
    check(h.level(TWO, now - 0.6, now - 0.1) > 0.05 and h.level(MEDIA, now - 0.6, now - 0.1) < 0.002,
          "the next song takes its place")


def restart(program):
    """The sound system starts anew, and then the engine is ended by force."""
    s = Sound(("speakers",))
    speakers = Tape(s, "speakers")
    settings()
    e = Engine(program)
    e.start()
    songs = [song("one.flac", ONE, 30), song("two.mp3", TWO, 30), song("three.ogg", THREE, 30)]
    e.ask("add", paths=songs)
    e.ask("next")
    e.wait(2)
    check(speakers.heard().when(ONE), "the show is heard")
    s.end()
    lost = e.note("output-lost", 5)
    check(lost, "it is said when the sound system is gone")
    s.begin()
    speakers = Tape(s, "speakers")
    back = e.note("output-back", 25)
    e.wait(0.5)
    check(back and speakers.heard().when(ONE), "the show is heard again once it is back", back)
    e.ask("next")
    e.wait(2.5)     # the running order is kept once a second
    e.process.kill()
    e.process.wait()
    wait_for(lambda: "pacat" not in out("pactl", "list", "clients"), 5)
    begin = speakers.now()
    e.told.clear()
    e.start()
    order = e.hello["order"]
    check([line.get("state") for line in order["lines"]] == ["played", "played", None] and order["position"] == 2,
          "after a crash the show is as it was", order)
    e.ask("next")
    e.wait(1)
    h = speakers.heard()
    check(h.when(THREE) and not h.level(TWO, begin + 0.3, begin + 1) > 0.02, "and goes on", (h.when(TWO), h.when(THREE)))
    second = subprocess.run([program], capture_output=True, text=True, timeout=5)
    check(second.returncode == 1 and "runs already" in second.stderr, "a second engine does not start", second)


def station(program):
    """What listeners get from a real Icecast server, also after a cut."""
    s = Sound(("speakers",))
    s.tone("mic_in", VOICE)
    s.tone("speakers", READER)
    settings(jingles={"1": song("jingle.wav", JINGLE, 1)})
    server = Station()
    e = Engine(program)
    e.start()
    e.ask("add", paths=[song("one.flac", ONE, 60, title="One", artist="Somebody")])
    where = {"host": "127.0.0.1", "port": server.PORT, "mount": "/live", "name": "Test Radio"}
    number = e.ask("station", settings=where, password="wrong")["station"]
    e.ask("broadcast", on=True)
    no = e.note("stream-refused", 10)
    check(no and no["why"] == "login", "a wrong password is said", no)
    for kind in ("mp3", "aac", "opus"):
        e.ask("station", station=number, settings=dict(where, format=kind), password=server.PASSWORD)
        e.ask("broadcast", on=True)
        check(e.note("stream-on", 10), f"on the air with {kind}", e.told)
        if kind == "mp3":
            e.ask("next")
        e.wait(1)
        listener = server.listen(kind, 7)
        e.wait(2)
        e.ask("listen", key=1)
        e.wait(1.5)
        e.ask("microphone", on=True)
        e.wait(2)
        e.ask("microphone", on=False)
        listener.wait(20)
        h = Heard(f"/tmp/{kind}.raw", TONES)
        check(h.length > 6 and sum(b - a for a, b in h.when(ONE, 0.01)) > h.length - 0.7, "listeners hear the song without a gap",
              (h.length, h.when(ONE, 0.01)))
        check(sum(b - a for a, b in h.when(VOICE)) > 1, "and the voice", h.when(VOICE))
        check(not h.when(READER, 0.005), "never the screen reader", h.when(READER, 0.005))
        check(not h.when(JINGLE, 0.005), "nor what the person listens to ahead", h.when(JINGLE, 0.005))
        if kind != "opus":
            told = server.status()
            check("Somebody - One" in str(told) and "Test Radio" in str(told), "the server knows the song", told)
        e.ask("broadcast", on=False)
        check(wait_for(lambda: not server.status(), 5), "off the air", server.status())
    e.ask("station", station=number, settings=where)
    e.ask("broadcast", on=True)
    e.note("stream-on", 10)
    e.told.clear()
    server.end()
    lost = e.note("stream-lost", 10)
    check(lost and lost.get("urgent"), "a cut is said", lost)
    e.wait(1)
    server.begin()
    check(e.note("stream-back", 20), "it comes back by itself", e.told)
    check(e.ask("hello")["air"].get("line"), "and the show went on")
    # Without a window, and with nothing playing, it stays on the air.
    e.ask("stop")
    check(wait_for(server.status, 10), "the server has the show again after the cut")
    e.ask("bye")
    e.link.close()
    gone = wait_for(lambda: not server.status(), 5)
    check(not gone and e.process.poll() is None, "the window may close", open("/tmp/engine.log").read()[-600:])
    e.process.terminate()
    check(wait_for(lambda: not server.status(), 5), "and when the sound part ends, the server is let go")
    command_lines = open("/tmp/engine.log").read()
    check(server.PASSWORD not in command_lines, "the password is not in the log")


if __name__ == "__main__":
    proved_private()
    {"show": show, "busy": busy, "devices": devices, "no-microphone": no_microphone, "restart": restart, "station": station, "media": media}[sys.argv[2]](
        sys.argv[1])
    finish()
