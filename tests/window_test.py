"""The window as a person uses it: with keys, in a display of its own, next to
the real file manager (Caja).

    tests/private.sh python3 tests/window_test.py PROGRAM PART

The parts can run at the same time: show, paste, jingles, crash, station,
breaks, record, schedule, rotation, folders, mute, computer. What the
window gives the screen reader to say is in a log; what is true is asked from
the engine, as a second window would."""

import os
import signal
import subprocess
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from rig import Engine, Heard, Sound, Station, check, finish, out, proved_private, song, start, wait_for  # noqa: E402
from sona_broadcast import words  # noqa: E402

SAID = "/tmp/said"


class Screen:
    def __init__(self):
        os.environ["GSETTINGS_BACKEND"] = "memory"
        os.environ["SONA_SAY_LOG"] = SAID
        os.environ["NO_AT_BRIDGE"] = "1"
        open(SAID, "w").close()
        start("Xvfb", ":7", "-screen", "0", "1280x900x24", "-nolisten", "tcp", log="screen.log")
        os.environ["DISPLAY"] = ":7"
        if not wait_for(lambda: out("xdotool", "getdisplaygeometry")):
            raise SystemExit("There is no display.")
        start("openbox", log="screen.log")
        time.sleep(0.5)

    def windows(self, name):
        return out("xdotool", "search", "--onlyvisible", "--name", name).split()

    def front(self, name):
        """Goes to a window and waits until it has the keyboard."""
        def there():
            found = self.windows(name)
            if not found:
                return False
            subprocess.run(["xdotool", "windowactivate", "--sync", found[-1]], capture_output=True, timeout=10)
            return out("xdotool", "getactivewindow").strip() == found[-1]
        if not wait_for(there, 15):
            raise SystemExit(f"There is no window called {name}.")
        time.sleep(0.2)

    def key(self, *keys, wait=0.25):
        for k in keys:
            subprocess.run(["xdotool", "key", "--clearmodifiers", k], timeout=10)
            time.sleep(wait)

    def type(self, text):
        subprocess.run(["xdotool", "type", "--delay", "20", text], timeout=20)

    def said(self):
        with open(SAID, encoding="utf-8") as f:
            return [line.rstrip("\n").split("|", 1)[1] for line in f if line.startswith(("SAY|", "READ|"))]

    def hears(self, words, seconds=6):
        """Whether something with these words was said since the last time."""
        def look():
            for i, s in enumerate(self.said()[self.at:]):
                if words in s:
                    self.at += i + 1
                    return True
            return False
        good = wait_for(look, seconds)
        return check(good, f"says: {words}", self.said()[self.at:])

    at = 0


def begin(program):
    s = Sound(("speakers",))
    d = Screen()
    p = start(program, log="window.log")
    d.front("Sona Broadcast Center")
    e = Engine(None)
    e.connect()
    return s, d, p, e


def titles(e):
    return " ".join(x["title"] for x in e.ask("hello")["order"]["lines"])


def order(e, wanted, what):
    return check(wait_for(lambda: titles(e) == wanted, 5), what, titles(e))


def end():
    for log in ("window.log", "screen.log"):
        with open("/tmp/" + log) as f:
            bad = [x for x in f if any(w in x for w in ("Traceback", "Error:", "CRITICAL", "Gtk-WARNING")) and "caja" not in x
                   # A drive of the real computer: /run is an empty one here.
                   and "Failed to measure available space" not in x]
        check(not bad, f"nothing went wrong in {log}", "".join(bad)[:1500])
    finish()


def show(program):
    _s, d, _p, e = begin(program)
    d.hears("The running order is empty")
    songs = [song(f"{n}.flac", 400, 30, title=n, artist="A") for n in ("one", "two", "three", "four")]
    e.ask("add", paths=songs)
    order(e, "one two three four", "four songs are there")
    d.key("space")
    d.hears("one, A, 0:30")
    d.key("ctrl+i")
    d.hears("You are not on the air. Playing: one by A")
    d.key("ctrl+t")
    d.hears("seconds")
    d.key("Down", "Down", "Down", "Return")
    d.hears("Next: four by A.")
    order(e, "one four two three", "Enter makes a song the next one")
    d.key("alt+Down")
    d.hears("After two.")
    d.key("alt+Up")
    d.hears("Before two.")
    order(e, "one four two three", "a song moves down and up")
    d.key("Delete")
    d.hears("Removed: four by A.")
    d.key("ctrl+z")
    d.hears("Removing is undone.")
    order(e, "one four two three", "a removed song comes back")
    d.key("ctrl+shift+a")
    d.hears("Automatic off")
    d.key("ctrl+shift+a")
    d.hears("Automatic on.")
    d.key("ctrl+m")
    check(wait_for(lambda: e.ask("hello")["air"]["microphone"], 3), "Control+M opens the microphone")
    d.key("ctrl+m")
    check(wait_for(lambda: not e.ask("hello")["air"]["microphone"], 3), "M closes it")
    d.key("ctrl+e")
    d.hears("3 songs to come")
    d.key("ctrl+f")
    d.type("three")
    d.key("Return", "ctrl+Return", wait=0.6)
    d.hears("three, A, 0:30")
    d.key("ctrl+shift+k")
    d.hears("All buttons are shown.")
    # In a row of buttons Space presses the button, and does not start a song.
    d.key("alt+1", "Tab", "Right", "Right")
    on_air = e.ask("hello")["air"]["line"]
    d.key("space")
    check(e.ask("hello")["air"].get("listening"), "Tab, Right, Right and Space listen ahead")
    d.key("Escape")
    check(not e.ask("hello")["air"].get("listening"), "Escape stops it")
    check(e.ask("hello")["air"]["line"] == on_air, "and the show has not changed")
    d.key("alt+1", "ctrl+BackSpace")
    d.hears("Stopped.")
    d.key("ctrl+h", wait=0.8)
    check(d.windows("Help for Sona"), "Control+H opens the help")
    d.key("Escape", wait=0.5)
    d.key("ctrl+comma", wait=1)
    check(d.windows("Settings"), "the settings open")
    d.key("Escape", wait=0.5)
    d.key("ctrl+q", wait=1)
    check(not d.windows("Sona Broadcast"), "Control+Q closes the window when nothing is playing")


def folder(name, *files):
    os.makedirs(f"/tmp/{name}", exist_ok=True)
    for n, seconds in files:
        song(f"{name}/{n}.flac", 400, seconds, title=n)
    return f"/tmp/{name}"


def paste(program):
    _s, d, _p, e = begin(program)
    d.hears("The running order is empty")
    d.key("ctrl+v")
    d.hears("There are no songs or folders to paste.")
    folder("Songs to pick", ("a", 5), ("b", 5), ("c", 5))
    folder("Shows/Älbum & more #1", ("2 y", 5), ("10 z", 5))
    # On a disk of its own: the others can only be read here, and Caja takes
    # /tmp for a part of them.
    empty = "/dev/shm/Empty place"
    os.makedirs(empty)
    ours = "Sona Broadcast Center"
    # One file, then all of them, then a folder, from the real file manager.
    start("caja", "--no-desktop", "--browser", "/tmp/Songs to pick", log="caja.log")
    d.front("Songs to pick")
    time.sleep(2)
    d.key("Home", "ctrl+c", wait=0.5)
    d.front(ours)
    d.key("ctrl+v")
    d.hears("Added: a. It is next.")
    d.front("Songs to pick")
    d.key("ctrl+a", "ctrl+c", wait=0.5)
    d.front(ours)
    d.key("ctrl+v")
    d.hears("Added 3 songs, 15 seconds, after a.")
    order(e, "a a b c", "all songs of a folder can be copied and pasted")
    start("caja", "--no-desktop", "--browser", "/tmp/Shows", log="caja.log")
    d.front("Shows")
    time.sleep(2)
    d.key("ctrl+a", "ctrl+c", wait=0.5)
    d.front(ours)
    d.key("End", "ctrl+v")
    d.hears("Added 2 songs, 10 seconds, after c.")
    order(e, "a a b c 2 y 10 z", "a whole folder can be pasted, in the order of its names")
    # Cut in the file manager: the files stay.
    d.front("Songs to pick")
    d.key("Home", "ctrl+x", wait=0.5)
    d.front(ours)
    d.key("ctrl+v")
    d.hears("Added: a")
    check(os.path.exists("/tmp/Songs to pick/a.flac"), "a file that was cut in the file manager stays")
    d.key("ctrl+z")
    d.hears("Adding is undone.")
    # Inside: copy two, paste them at the end.
    d.key("Home", "Down", "shift+Down")
    d.hears("2 selected")
    d.key("ctrl+c")
    d.hears("Copied: 2 songs.")
    d.key("End", "ctrl+v")
    d.hears("Added 2 songs")
    order(e, "a a b c 2 y 10 z a b", "songs are copied inside the running order")
    # Cut two, paste them in the middle, once.
    d.key("End", "shift+Up", "ctrl+x")
    d.hears("Cut: 2 songs.")
    order(e, "a a b c 2 y 10 z a b", "what is cut stays until it is pasted")
    d.key("Home", "ctrl+v")
    d.hears("Moved: 2 songs.")
    order(e, "a a b a b c 2 y 10 z", "songs are moved with cut and paste")
    d.key("ctrl+v")
    d.hears("There are no songs or folders to paste.")
    # Out, into a folder of the file manager.
    d.key("End", "ctrl+c")
    d.hears("Copied: 10 z.")
    start("caja", "--no-desktop", "--browser", empty, log="caja.log")
    d.front("Empty place")
    time.sleep(2)
    d.key("ctrl+v")
    check(wait_for(lambda: os.listdir(empty) == ["10 z.flac"], 6), "a song is copied into a folder", os.listdir(empty))
    check(os.path.exists("/tmp/Shows/Älbum & more #1/10 z.flac"), "and stays where it was")
    # Cut here, pasted there: nobody's music is moved.
    d.front(ours)
    d.key("Home", "ctrl+x")
    d.hears("Cut: a.")
    d.front("Empty place")
    d.key("ctrl+v", wait=1.5)
    check(os.listdir(empty) == ["10 z.flac"] and len(os.listdir("/tmp/Songs to pick")) == 3,
          "what is cut here moves no files", os.listdir(empty))


def jingles(program):
    _s, d, _p, e = begin(program)
    d.hears("The running order is empty")
    folder("Jingles", ("bell", 3))
    start("caja", "--no-desktop", "--browser", "/tmp/Jingles", log="caja.log")
    d.front("Jingles")
    time.sleep(2)
    d.key("ctrl+a", "ctrl+c", wait=0.5)
    d.front("Sona Broadcast Center")
    d.key("alt+2", "Down", "ctrl+v")
    d.hears("F2: bell.")
    check(wait_for(lambda: [j["key"] for j in e.ask("hello")["jingles"]] == [2], 3), "a sound is pasted on F2")
    d.key("alt+1", "F2")
    check(e.ask("hello")["air"]["jingles"] == [2], "F2 plays it")
    d.key("F2")
    check(wait_for(lambda: e.ask("hello")["air"]["jingles"] == [], 3), "F2 stops it")
    d.key("ctrl+F5")
    d.hears("Nothing is on that key.")
    d.key("alt+2", "ctrl+c")
    d.hears("Copied: bell.")
    d.key("alt+1", "ctrl+v")
    d.hears("Added: bell. It is next.")
    d.key("alt+2", "Delete")
    d.hears("F2 is empty now.")


def crash(program):
    _s, d, p, e = begin(program)
    d.hears("The running order is empty")
    e.ask("add", paths=[song(f"{n}.flac", 400, 60, title=n) for n in ("one", "two")])
    d.key("space")
    d.hears("one, 1:00")
    before = e.ask("hello")["air"]["position"]
    p.send_signal(signal.SIGKILL)
    p.wait(5)
    time.sleep(1)
    check(e.ask("hello")["air"]["position"] > before + 0.7, "the show goes on when the window is killed")
    q = start(program, log="window.log")
    d.front("Sona Broadcast Center")
    d.hears("Playing: one")
    d.key("ctrl+q", wait=1)
    check(d.windows("The show is still running"), "it asks before it closes")
    d.key("Return")
    check(wait_for(lambda: q.poll() is not None, 5), "the window closes")
    check(e.ask("hello")["air"].get("line"), "and the show goes on")
    # The sound part is killed: the window brings it back with its songs.
    start(program, log="window.log")
    d.front("Sona Broadcast Center")
    d.hears("Playing: one")
    pid = engine_pid()
    os.kill(pid, signal.SIGKILL)
    d.hears("The sound part stopped")
    d.hears("to come. Nothing is playing.")


def station(program):
    """Going on air for the first time, with the keyboard only."""
    _s, d, _p, e = begin(program)
    server = Station()
    d.hears("The running order is empty")
    e.ask("add", paths=[song("one.flac", 400, 60, title="one")])
    # Control+N works in the list of stations also while it is empty.
    d.key("ctrl+shift+b", wait=0.8)
    d.key("ctrl+n", wait=0.8)
    check(d.windows("New station"), "Control+N asks for the first station in the empty list")
    d.key("Escape", wait=0.5)
    d.key("Escape", wait=0.5)
    # The buttons: only the important ones, and each can be reached.
    d.key("alt+1", "shift+Tab", "space", wait=0.8)
    check(d.windows("New station"), "the first button is Go on air, and asks for the station")
    d.key("Return", wait=0.8)
    check(d.windows("The address is missing"), "it says what is missing")
    d.key("Return", wait=0.5)
    d.type(f"http://127.0.0.1:{server.PORT}/live")
    d.key("alt+w")
    d.type(server.PASSWORD)
    d.key("alt+n")
    d.type("Test Radio")
    d.key("Return")
    d.hears("Connecting.")
    d.hears("You are on the air at Test Radio.")
    d.key("alt+1", "space")
    d.hears("one, 1:00")
    server.listen("heard", 3).wait(20)
    check(sum(b - a for a, b in Heard("/tmp/heard.raw", (400,)).when(400)) > 2, "listeners hear the song")
    d.key("ctrl+i")
    d.hears("You are on the air at Test Radio. Playing: one")
    server.end()
    d.hears("You are off the air.")
    server.begin()
    d.hears("You are back on the air at Test Radio.", 20)
    d.key("ctrl+b", wait=0.6)
    check(d.windows("Go off the air"), "it asks before it goes off the air")
    d.key("Return", wait=0.5)
    check(e.ask("hello")["stream"]["state"] == "on", "Enter stays on the air")
    d.key("ctrl+b", wait=0.6)
    d.key("alt+g")
    d.hears("You are off the air.")
    check(e.ask("hello")["stream"]["state"] == "off", "and Alt+G goes off")
    check(e.ask("hello")["air"].get("line"), "the song plays on")
    # The second time nothing is asked.
    d.key("ctrl+b")
    d.hears("You are on the air at Test Radio.")
    # The list of stations.
    d.key("ctrl+shift+b", wait=0.8)
    check(d.windows("Your stations"), "Control+Shift+B opens the list of stations", open("/tmp/window.log").read()[-900:])
    now = lambda: {s["name"]: s for s in e.ask("hello")["settings"]["stations"]}      # noqa: E731
    d.key("ctrl+n", wait=0.8)
    check(d.windows("New station"), "Control+N asks for a new one")
    d.type(f"http://127.0.0.1:{server.PORT}/second")
    d.key("alt+w")
    d.type(server.PASSWORD)
    d.key("alt+n")
    d.type("Second Radio")
    d.key("Return")
    d.hears("Added. It is being connected now.")
    d.hears("You are on the air at Second Radio too.")
    check(wait_for(lambda: isinstance(server.status(), list), 10), "the server has the show twice", server.status())
    # The keyboard is on the new one now.
    d.key("space", wait=0.8)
    check(d.windows("Stop sending to Second Radio?"), "it asks before listeners lose the show")
    d.key("Return")
    check(now()["Second Radio"]["use"], "Enter keeps sending")
    d.key("space", wait=0.8)
    check(d.windows("Stop sending to Second Radio?"), "the box was checked again, so Space asks again")
    d.key("alt+s")
    d.hears("Second Radio does not get your show any more.")
    check(not now()["Second Radio"]["use"] and now()["Test Radio"]["use"], "and only that one is not used", now())
    check(e.ask("hello")["stream"]["state"] == "on", "the other station still has the show")
    d.key("space")
    d.hears("Second Radio is being connected now.")
    d.hears("You are on the air at Second Radio too.")
    # Its password can be shown. It is copied out of the field into the name:
    # that works only while it can be seen.
    d.key("Return", wait=0.8)
    check(d.windows("Change Second Radio"), "Enter changes a station")
    d.key("alt+w", "ctrl+a", "ctrl+c", "alt+n", "End", "ctrl+v", "Return")
    d.hears("Saved.")
    check("Second Radio" in now(), "the password is hidden at first", list(now()))
    d.key("Return", wait=0.8)
    d.key("alt+h", "alt+w", "ctrl+a", "ctrl+c", "alt+n", "ctrl+a", "ctrl+v", "Return")
    d.hears("Saved. It connects again")
    check(server.PASSWORD in now(), "and shown when it is asked for", list(now()))
    d.key("Return", wait=0.8)
    d.key("alt+n", "ctrl+a")
    d.type("Second Radio")
    d.key("Return")
    d.hears("Saved. It connects again")
    d.hears("You are on the air at Second Radio too.")
    # A name that only the person sees: nobody is cut off for it.
    d.key("Return", wait=0.8)
    d.key("alt+l")
    d.type("My second one")
    d.key("Return")
    d.hears("Saved.")
    time.sleep(0.5)
    kept = e.ask("hello")
    check(now()["Second Radio"]["label"] == "My second one", "it has a name for the list", now())
    check([(x["station"], x["state"]) for x in kept["stream"]["stations"]] == [("Test Radio", "on"), ("My second one", "on")],
          "and it stays on the air, under that name", kept["stream"])
    status = server.status()
    check("Second Radio" in str(status) and "My second one" not in str(status), "listeners see the other name", status)
    # The button: to both again, after the show went off the air.
    d.key("alt+b")
    d.hears("You are on the air at Test Radio and My second one already.")
    e.ask("broadcast", on=False)
    wait_for(lambda: e.ask("hello")["stream"]["state"] == "off", 5)
    time.sleep(0.5)
    d.key("alt+b")
    d.hears("Connecting.")
    check(wait_for(lambda: [x["state"] for x in e.ask("hello")["stream"].get("stations") or []] == ["on", "on"], 15),
          "the button goes on the air at both", e.ask("hello")["stream"])
    e.ask("broadcast", on=False)
    time.sleep(0.5)
    # Only the one that is checked.
    e.ask("station-use", station=1, on=False)
    time.sleep(0.5)
    d.key("alt+b")
    check(wait_for(lambda: [(x["id"], x["state"]) for x in e.ask("hello")["stream"].get("stations") or []] == [(2, "on")], 15),
          "the button goes only to what is checked", e.ask("hello")["stream"])
    time.sleep(0.5)
    e.ask("station", station=2, settings={"label": ""})
    d.key("ctrl+shift+g")
    d.hears("You are on the air at Second Radio already.")
    d.key("Escape", wait=0.5)
    # Its key in the main window only starts.
    d.key("ctrl+shift+g")
    d.hears("You are on the air at Second Radio already.")
    check(not d.windows("Go off the air?") and e.ask("hello")["stream"]["state"] == "on", "the key never stops the show")
    e.ask("station-use", station=2, on=False)
    time.sleep(0.5)
    d.key("ctrl+shift+g")
    d.hears("No station is checked. Control+Shift+B opens your stations")
    e.ask("station-use", station=2, on=True)
    time.sleep(0.5)
    d.key("ctrl+shift+g")
    d.hears("Connecting.")
    check(wait_for(lambda: [(x["id"], x["state"]) for x in e.ask("hello")["stream"].get("stations") or []] == [(2, "on")], 15),
          "the key goes only to what is checked", e.ask("hello")["stream"])
    d.key("ctrl+shift+b", wait=0.8)
    d.key("End")
    d.key("Delete", wait=0.8)
    check(d.windows("Remove Second Radio?"), "Delete asks before it removes a station")
    d.key("Return", wait=0.4)
    check("Second Radio" in now(), "Enter keeps it")
    d.key("Delete", wait=0.8)
    d.key("alt+r")
    d.hears("Second Radio is removed.")
    check(list(now()) == ["Test Radio"], "and then it is gone", now())
    d.key("Escape", wait=0.5)
    check(not d.windows("Your stations"), "Escape closes the list")


def breaks(program):
    """A place to talk between two songs."""
    _s, d, _p, e = begin(program)
    d.hears("The running order is empty")
    e.ask("add", paths=[song(f"{n}.flac", 400, 5, title=n) for n in ("one", "two")])
    order(e, "one two", "two songs are there")
    d.key("Home", "ctrl+k")
    d.hears("Talk break added after one.")
    order(e, "one Talk break two", "the break is between them")
    d.key("ctrl+l")
    d.hears("That is a talk break.")
    d.key("ctrl+e")
    d.hears("2 songs to come")
    d.key("Home", "space")
    d.hears("one, 0:05")
    d.hears("Talk break. Then two.", 12)
    time.sleep(1.5)
    check(not e.ask("hello")["air"].get("line"), "nothing plays while there is time to talk")
    d.key("space")
    d.hears("two, 0:05")
    # The key for a whole break.
    d.key("ctrl+shift+t", wait=0.5)
    now = e.ask("hello")["air"]
    check(now["microphone"] and not now.get("line"), "Control+Shift+T stops the music and opens the microphone", now)
    e.ask("add", paths=["/tmp/one.flac"], after=e.ask("hello")["order"]["lines"][-1]["id"])
    d.key("ctrl+shift+t", wait=0.5)
    now = e.ask("hello")["air"]
    check(not now["microphone"] and now.get("line"), "and again: the next song plays", now)
    d.key("ctrl+z", "ctrl+BackSpace")
    d.hears("Stopped.")
    d.key("ctrl+Delete")
    e.ask("add", paths=["/tmp/one.flac", "", "/tmp/two.flac"])
    order(e, "one Talk break two", "a new order")
    # Copied and moved like a song.
    d.key("Home", "Down", "ctrl+c")
    d.hears("Copied: Talk break.")
    d.key("End", "ctrl+v")
    order(e, "one Talk break two Talk break", "a break can be copied")
    d.key("ctrl+x")
    d.hears("Cut: Talk break.")


def record(program):
    """A recording, with the keyboard only."""
    _s, d, _p, e = begin(program)
    d.hears("The running order is empty")
    e.ask("add", paths=[song(f"{n}.flac", 400, 60, title=n, artist="A") for n in ("one", "two")])
    d.key("space", "ctrl+r")
    d.hears("Recording.")
    d.key("ctrl+i")
    d.hears("It is being recorded. Playing: one")
    time.sleep(2)
    d.key("space")
    time.sleep(4)
    d.key("ctrl+r")
    d.hears("in the folder Sona Broadcasts. Its cue sheet has 2 titles.")
    made = sorted(os.listdir("/tmp/home/Music/Sona Broadcasts"))
    check([os.path.splitext(m)[1] for m in made] == [".cue", ".mp3"], "there is one recording and its cue sheet", made)
    # It is moved away from its cue sheet and renamed, and still says its songs.
    os.makedirs("/tmp/home/Music/Old shows")
    os.rename("/tmp/home/Music/Sona Broadcasts/" + made[1], "/tmp/home/Music/Old shows/My show.mp3")
    d.key("ctrl+BackSpace", "ctrl+Delete")
    d.hears("Emptied.")
    d.key("ctrl+n", wait=1.2)
    d.type("/tmp/home/Music/Old shows/My show.mp3")
    d.key("Return")
    d.hears("Added: My show. It is next.")
    d.key("space")
    d.hears("one by A")
    d.key("ctrl+i")
    d.hears("Playing: My show, now one by A")
    d.hears("two by A", 10)
    d.key("ctrl+BackSpace", "ctrl+Delete")
    # By way of the cue sheet, which finds the recording.
    d.key("ctrl+n", wait=1.2)
    d.type("/tmp/home/Music/Sona Broadcasts/" + made[0])
    d.key("Return")
    d.hears("Added: My show. It is next.")
    d.key("Home", "ctrl+l")
    d.hears("one by A")
    d.key("ctrl+i")
    d.hears("You are listening to one by A.")
    d.key("Escape", "space")
    # Another folder, and every show by itself.
    os.makedirs("/tmp/home/Music/Elsewhere")
    d.key("ctrl+comma", wait=1)
    d.key("alt+r", wait=1.2)
    check(d.windows("The folder for recordings"), "the settings ask for the folder")
    d.type("/tmp/home/Music/Elsewhere")
    d.key("Return", wait=1)
    d.key("alt+v", "alt+s", wait=0.6)
    d.hears("Saved.")
    now = e.ask("hello")["settings"]
    check(now["record_folder"] == "/tmp/home/Music/Elsewhere" and now["record_on_air"], "the folder is another one", now)
    d.key("ctrl+r")
    d.hears("Recording.")
    time.sleep(1)
    d.key("ctrl+q", wait=1)
    check(d.windows("The show is still running"), "it asks before it closes")
    d.key("alt+s", wait=1)
    check(wait_for(lambda: not e.ask("hello")["air"].get("recording"), 5), "the recording ends with the show")
    check(len(os.listdir("/tmp/home/Music/Elsewhere")) == 2, "and is in the folder that was chosen")


def place(program):
    """A playlist that starts its own recording, with the keyboard only."""
    _s, d, _p, e = begin(program)
    d.hears("The running order is empty")
    e.ask("add", paths=[song(f"{n}.flac", 400, 6, title=n) for n in ("one", "two")])
    order(e, "one two", "two songs are there")
    os.makedirs("/tmp/home/Music/My shows")
    d.key("Home", "ctrl+shift+r", wait=0.8)
    check(d.windows("Start recording here"), "Control+Shift+R asks for the name and the folder")
    d.type("Friday show")
    d.key("alt+f", wait=1.2)
    check(d.windows("The folder for recordings"), "and the folder can be chosen")
    d.type("/tmp/home/Music/My shows")
    d.key("Return", wait=1)
    d.key("alt+a")
    d.hears("Added. Friday show starts before one.")
    order(e, "Start recording: Friday show one two", "the place is before the first song")
    # Enter on it changes it.
    d.key("Return", wait=0.8)
    check(d.windows("Start recording here"), "Enter on the place opens it again")
    d.type("Saturday show")
    d.key("Return")
    d.hears("Saved. Saturday show starts before one.")
    here = e.ask("hello")["order"]["lines"][0]["record"]
    check(here == {"name": "Saturday show", "folder": "/tmp/home/Music/My shows"}, "the folder stayed", here)
    d.key("Return", wait=0.8)
    d.key("Escape", wait=0.5)
    # Then songs and talk breaks as usual.
    d.key("ctrl+k")
    d.hears("Talk break added after Start recording: Saturday show.")
    d.key("ctrl+z")
    order(e, "Start recording: Saturday show one two", "the break is taken back")
    d.key("Home", "ctrl+l")
    d.hears("A recording starts there.")
    d.key("ctrl+c")
    d.hears("Copied: Start recording: Saturday show.")
    d.key("End", "ctrl+v")
    order(e, "Start recording: Saturday show one two Start recording: Saturday show", "the place can be copied")
    d.key("ctrl+z")
    # Saved and opened again.
    e.ask("save", path="/tmp/home/Music/list.m3u8")
    d.key("ctrl+Delete")
    d.hears("Emptied.")
    e.ask("open", path="/tmp/home/Music/list.m3u8", after=0)
    order(e, "Start recording: Saturday show one two", "the playlist brings it back")
    d.key("ctrl+e")
    d.hears("2 songs to come")
    d.key("space")
    d.hears("Recording Saturday show.")
    d.hears("one, 0:06")
    d.hears("two, 0:06", 10)
    d.key("ctrl+r")
    d.hears("It is called Saturday show, in the folder My shows. Its cue sheet has 2 titles.")
    made = sorted(os.listdir("/tmp/home/Music/My shows"))
    check(made == ["Saturday show.cue", "Saturday show.mp3"], "the recording and its cue sheet have the name", made)
    # A recording that stops by itself.
    d.key("ctrl+BackSpace", "ctrl+Delete")
    d.hears("Emptied.")
    e.ask("add", paths=["/tmp/one.flac"])
    e.ask("record-here", settings={"name": "Short", "folder": "/tmp/home/Music/My shows"}, before=0)
    e.ask("add", paths=["/tmp/one.flac"], after=e.ask("hello")["order"]["lines"][-1]["id"])
    order(e, "one Start recording: Short one", "a new order")
    d.key("End", "ctrl+shift+f")
    d.hears("Added. The recording stops after one.")
    order(e, "one Start recording: Short one Stop recording", "the place is after the last song")
    d.key("Return")
    d.hears("The recording stops there. Delete takes that place out.")
    d.key("Home", "space")
    d.hears("Recording Short.", 12)
    d.hears("Recorded 6 seconds. It is called Short", 12)
    check(not e.ask("hello")["air"].get("recording"), "nothing is recorded any more")
    d.key("ctrl+Delete")
    d.hears("Emptied.")
    e.ask("add", paths=["/tmp/two.flac"])
    d.key("space")
    d.hears("two, 0:06")
    # A folder where nothing can be written: the show goes on.
    e.ask("record-here", settings={"name": "Bad", "folder": "/tmp/one.flac"}, before=0)
    e.ask("add", paths=["/tmp/one.flac"], after=e.ask("hello")["order"]["lines"][-1]["id"])
    d.hears("The recording Bad did NOT start. Nothing can be written in its folder.", 12)
    d.hears("one, 0:06")


def schedule(program):
    """An entry made and changed with the keyboard, which then plays by itself
    with no window."""
    _s, d, p, e = begin(program)
    d.hears("The running order is empty")
    folder("Morning", ("a", 40), ("b", 40), ("c", 40))
    now = lambda: e.ask("hello")["schedule"]     # noqa: E731
    d.key("ctrl+shift+s", wait=0.8)
    check(d.windows("Your schedule"), "Control+Shift+S opens the schedule")
    d.key("ctrl+n", wait=0.8)
    check(d.windows("New entry"), "Control+N asks for the first entry")
    d.type("Wake up")
    d.key("alt+t", "ctrl+a")
    d.type("soon")
    d.key("Return", wait=0.8)
    check(d.windows("That is not a time"), "it says when a time is not one")
    d.key("Return", wait=0.5)
    d.key("ctrl+a")
    d.type("3:15 am")
    d.key("Return", wait=0.8)
    check(d.windows("There is nothing to play"), "and when there is nothing in it")
    d.key("Return", wait=0.5)
    d.key("alt+f", wait=1.2)
    d.type("/tmp/Morning")
    d.key("Return", wait=1)
    d.key("alt+d", "Down", "alt+e", "Down", "Down", "alt+h", "ctrl+a")     # Monday to Friday; some songs
    d.type("2")
    d.key("alt+s")
    d.hears("Added. Next: Wake up, ")
    got = now()
    check(len(got) == 1 and (got[0]["name"], got[0]["minute"], got[0]["days"], got[0]["paths"], got[0]["take"],
                             got[0]["count"]) == ("Wake up", 195, [0, 1, 2, 3, 4], ["/tmp/Morning"], "songs", 2),
          "the entry is as it was typed", got)
    # The keyboard is on the new line.
    d.key("space")
    d.hears("Wake up is switched off.")
    check(not now()[0]["on"], "Space switches it off")
    d.key("space")
    d.hears("Wake up is switched on.")
    # Another time: the next minute that is far enough away, every day.
    soon = time.localtime(time.time() + 75)
    d.key("Return", wait=0.8)
    check(d.windows("Change Wake up"), "Enter changes it")
    d.key("alt+t", "ctrl+a")
    d.type(time.strftime("%H:%M", soon))
    d.key("alt+d", "Up", "alt+s")
    d.hears("Saved. Next: Wake up, ")
    got = now()
    check(got[0]["minute"] == soon.tm_hour * 60 + soon.tm_min and len(got[0]["days"]) == 7 and got[0]["count"] == 2,
          "only the time and the days are others", got)
    d.key("Escape", wait=0.5)
    d.key("ctrl+q", wait=0.8)
    check(d.windows("The schedule is switched on"), "it asks before it closes")
    d.key("Return")
    check(wait_for(lambda: p.poll() is not None, 5), "the window closes")
    playing = wait_for(lambda: e.ask("hello")["air"].get("line"), 80, 0.3)
    began = time.localtime()
    check(playing and (began.tm_hour, began.tm_min) == (soon.tm_hour, soon.tm_min), "it plays at its time, with no window",
          (playing, began))
    check(titles(e) == "a b", "two songs came", titles(e))
    start(program, log="window.log")
    d.front("Sona Broadcast Center")
    d.hears("Playing: a")
    d.key("ctrl+z")
    d.hears("What the schedule added is taken out.")
    d.key("ctrl+shift+s", wait=0.8)
    d.key("Delete", wait=0.8)
    check(d.windows("Remove Wake up"), "Delete asks first")
    d.key("alt+k", "Escape", wait=0.5)
    d.key("ctrl+q", wait=0.8)
    pid = engine_pid()
    d.key("alt+t", wait=1)
    check(wait_for(lambda: not os.path.exists(f"/proc/{pid}/cmdline") or not open(f"/proc/{pid}/cmdline").read(), 5),
          "the schedule can be stopped with the window")


def rotation(program):
    """A playlist for each hour, made with the keyboard, switched off and on."""
    _s, d, p, e = begin(program)
    d.hears("The running order is empty")
    folder("Soul", ("a", 600), ("b", 600))
    folder("Jazz", ("c", 600), ("d", 600))
    made = "/tmp/home/Music/Sona Broadcast Playlists/Station"
    d.key("ctrl+shift+s", wait=0.8)
    d.key("ctrl+shift+n", wait=0.8)
    check(d.windows("New rotation for every hour"), "Control+Shift+N in the schedule asks for a rotation")
    d.type("Station")
    # It fits on a small screen, with everything open too.
    def high():
        place = out("xdotool", "getwindowgeometry", "--shell", d.windows("New rotation for every hour")[-1])
        return int(next(x for x in place.splitlines() if x.startswith("HEIGHT=")).split("=")[1])
    check(high() < 690, "the window is not higher than a small screen", high())
    d.key("alt+l", "alt+d", "End", "alt+y", "Down", "Down", wait=0.5)
    check(high() < 690, "and not when all of it is used", high())
    d.key("alt+l", "alt+d", "Home", "alt+y", "Home", wait=0.5)
    for name in ("Soul", "Jazz"):
        d.key("alt+f", wait=1.2)
        d.type("/tmp/" + name)
        d.key("Return", wait=1)
        d.hears(f"Added: the folder {name}, 2 songs.")
    d.key("alt+f", wait=1.2)
    d.type("/tmp/Jazz")
    d.key("Return", wait=1)
    d.hears("That is in the list already.")
    # Only in some months: none is checked yet.
    d.key("alt+y", "Down", "alt+s", wait=0.8)
    check(d.windows("No month is checked") or d.windows("Warning"), "a month has to be checked")
    d.key("Return", wait=0.5)
    d.key("alt+y", "Down", "alt+1", "ctrl+a")       # from one date to another
    d.type("January 1")
    d.key("alt+2", "ctrl+a")
    d.type("December 31st")
    d.key("alt+s")
    d.hears("Added. Next: Station, ")
    d.hears("Generating playlists. 24 to make.")
    d.hears("24 playlists generated. The schedule is ready until ")
    one = e.ask("hello")["schedule"][0]
    check((one["take"], one["minute"], one["days"], one["from"], one["to"], one["mix"], len(one["paths"])) ==
          ("hours", 0, list(range(7)), "01-01", "12-31", True, 2), "the rotation is as it was typed", one)
    files = sorted(os.listdir(made))
    soon = time.localtime(time.time() // 3600 * 3600 + 3600)
    name = f"{time.strftime('%A %B', soon)} {words.nth(soon.tm_mday)}, {soon.tm_year} {words.minute(soon.tm_hour * 60)}.m3u8"
    check(len(files) == 24 and name in files, "there is a playlist for each hour of a day", (name, files))
    with open(f"{made}/{name}") as f:
        text = f.read()
    check(text.count("/tmp/Soul/") == 3 == text.count("/tmp/Jazz/"), "an hour of both folders", text)
    # Off for a show of one's own, from the window of the schedule too.
    d.key("ctrl+shift+d")
    d.hears("The schedule is switched off.")
    d.key("Escape", wait=0.5)
    check(e.ask("hello")["settings"]["schedule_off"], "it is off")
    d.key("ctrl+shift+d")
    d.hears("The schedule is switched on.")
    check(wait_for(lambda: e.ask("hello")["air"].get("line"), 10), "switched on, it goes into the hour that is running")
    d.hears("Loading the playlist ")
    d.hears("From the schedule: Station, ")
    d.key("ctrl+shift+d")
    d.hears("went out of the running order") if len(e.ask("hello")["order"]["lines"]) > 1 else None
    d.key("ctrl+q", wait=0.8)
    check(d.windows("The show is still running"), "it asks before it closes")
    d.key("Escape", wait=0.5)
    p.terminate()


def scan(program):
    """It is said how far it is while thousands of songs are read."""
    _s, d, p, e = begin(program)
    d.hears("The running order is empty")
    folder("Many", ("first", 1))
    one = "/tmp/Many/" + os.listdir("/tmp/Many")[0]
    for n in range(2999):
        os.link(one, f"/tmp/Many/{n}{os.path.splitext(one)[1]}")
    d.key("ctrl+shift+s", wait=0.8)
    d.key("ctrl+shift+n", wait=0.8)
    d.type("Station")
    d.key("alt+f", wait=1.2)
    d.type("/tmp/Many")
    d.key("Return", wait=1)
    d.hears("Added: the folder Many, 3,000 songs." if "," in words.count(3000, "song") else "Added: the folder Many, 3000 songs.")
    d.key("alt+s")
    d.hears("Added. Next: Station, ")
    d.hears("Generating playlists. 24 to make.")
    d.hears("are ready. ", 15)
    d.hears("songs read so far.", 15)
    d.key("ctrl+shift+d")
    d.hears("The schedule is switched off.")
    d.key("Escape", wait=0.5)
    d.key("ctrl+shift+n", wait=1.2)
    d.type("/tmp/Many")
    d.key("Return")
    d.hears("Reading the files.", 10)
    d.hears(" of 3000 are ready.", 15)
    d.hears("Added 3000 songs", 60)
    p.terminate()


def folders(program):
    """New songs in a folder come into the playlists of its rotation."""
    _s, d, p, e = begin(program)
    d.hears("The running order is empty")
    folder("Soul", ("a", 600), ("b", 600))
    e.ask("entry", settings={"name": "Station", "take": "hours", "days": list(range(7)), "paths": ["/tmp/Soul"]})
    d.hears("24 playlists generated")
    folder("Soul/Album", ("new", 600))
    d.hears("Station: 1 new song in the folders.", 125)
    d.hears("Generating playlists. 24 to make.")
    d.hears("24 playlists generated")
    made = "/tmp/home/Music/Sona Broadcast Playlists/Station"
    texts = []
    for name in os.listdir(made):
        with open(f"{made}/{name}") as f:
            texts.append(f.read())
    check(len(texts) == 24 and all("/tmp/Soul/Album/new" in t for t in texts), "every hour to come has the new song", texts[:2])
    p.terminate()


def mute(program):
    """The show is muted here and goes on for listeners, and beeps tell that a
    song plays while the person is in another window."""
    s, d, p, e = begin(program)
    d.hears("The running order is empty")
    e.ask("set", settings={"progress_seconds": 1, "end_warning": 0})
    e.ask("add", paths=[song("long.flac", 400, 90, title="long")])
    os.makedirs("/tmp/Other place")
    start("caja", "--no-desktop", "--browser", "/tmp/Other place", log="caja.log")
    d.front("Other place")
    time.sleep(1)
    d.front("Sona Broadcast Center")
    path = s.record("speakers")
    marks = {}

    def during(name, seconds=3.5):
        time.sleep(0.8)         # until the sound that was there before is over
        begin_ = os.path.getsize(path) / 8 / 48000
        time.sleep(seconds)
        marks[name] = begin_, os.path.getsize(path) / 8 / 48000 - 0.1
    d.key("space")
    during("heard")
    d.key("ctrl+shift+m")
    d.hears("Muted on this computer. Your stations and a recording still get the show.")
    during("muted")
    d.key("ctrl+i")
    d.hears("The show is muted on this computer.")
    d.key("ctrl+comma", wait=1)
    check(d.windows("Settings"), "the settings are open")
    high = out("xdotool", "getwindowgeometry", "--shell", d.windows("Settings")[-1])
    check(int(high.split("HEIGHT=")[1].split()[0]) < 690, "and not higher than a small screen", high)
    during("in a dialog")
    d.key("Escape", "F10", wait=0.5)
    during("in a menu")
    d.key("Escape", "Escape", wait=0.3)
    d.front("Other place")
    during("elsewhere", 5.5)
    d.front("Sona Broadcast Center")
    during("back")
    d.key("ctrl+shift+p")
    d.hears("Progress beeps are off.")
    d.front("Other place")
    during("switched off")
    d.front("Sona Broadcast Center")
    d.key("ctrl+shift+p")
    d.hears("Progress beeps are on.")
    d.key("ctrl+q", wait=0.8)
    d.key("alt+l", wait=0.5)
    check(wait_for(lambda: p.poll() is not None, 5), "the window is closed, and the show goes on")
    during("without the window", 5.5)
    start(program, log="window.log")
    d.front("Sona Broadcast Center")
    d.hears("The show is muted on this computer.")
    d.key("ctrl+shift+m")
    d.hears("You hear the show again.")
    during("heard again")
    h = Heard(path, (400,))

    def sounds(name):
        a, b = marks[name]
        quiet = h.quiet(a, b, 0.005)
        return len(quiet) - 1 if quiet else None      # the sounds between the silences
    for name in ("heard", "heard again"):
        check(h.level(400, *marks[name]) > 0.05, f"{name}: the song", h.level(400, *marks[name]))
    for name in ("muted", "in a dialog", "in a menu", "back", "switched off"):
        check(sounds(name) == 0, f"{name}: silence", (sounds(name), h.quiet(*marks[name], 0.005)))
    for name in ("elsewhere", "without the window"):
        check(4 <= (sounds(name) or 0) <= 6, f"{name}: a beep each second", (sounds(name), h.quiet(*marks[name], 0.005)))
    check(e.ask("hello")["air"].get("line"), "the song played all the time")


def computer(program):
    """Started with the computer: the schedule goes on when it is switched on,
    and nothing plays when it is off."""
    s, d, p, e = begin(program)
    d.hears("The running order is empty")
    folder("Soul", ("a", 1500), ("b", 1500), ("c", 1500))
    e.ask("entry", settings={"name": "Station", "take": "hours", "every": 6, "days": list(range(7)), "paths": ["/tmp/Soul"]})
    d.hears("4 playlists generated.")
    d.key("ctrl+shift+s", wait=0.8)
    d.key("alt+t")
    d.hears("From now on it starts with the computer.")
    with open("/tmp/home/config/autostart/sona-broadcast.desktop") as f:
        command = next(x for x in f if x.startswith("Exec="))[5:].split()
    check(command[0] == os.path.basename(program), "the file starts this program", command)

    def restart(words_):
        """All of it ends, as with the computer, and begins again."""
        nonlocal p, e
        p.terminate()       # first, or it starts the sound part again
        p.wait(5)
        e.ask("quit")
        check(wait_for(lambda: not os.path.exists("/tmp/run/sona-broadcast.sock"), 5), "the sound part has ended")
        p = start(program, *command[1:], log="window.log")
        d.front("Sona Broadcast Center")
        d.hears(words_)
        e = Engine(None)
        e.connect()
    d.key("Escape", wait=0.3)
    restart("Started with the computer. The schedule is on.")
    d.hears("Loading the playlist ")
    d.hears("From the schedule: Station, ")
    check(wait_for(lambda: e.ask("hello")["air"].get("line"), 10), "the schedule plays")
    # Off for a show of one's own: the running order can be emptied, and stays so.
    d.key("ctrl+shift+d")
    d.hears("The schedule is switched off.")
    e.ask("add", paths=[song("own.flac", 400, 5, title="own")])
    d.key("ctrl+Delete")
    d.hears("Emptied.")
    time.sleep(2)
    now = e.ask("hello")
    check([x["id"] for x in now["order"]["lines"]] == [now["air"].get("line")], "only the song that plays is left", now["order"])
    restart("The schedule is not on, so nothing plays by itself.")
    time.sleep(3)
    check(not e.ask("hello")["air"].get("line"), "nothing plays")
    # On the air by itself, at the station that is chosen from the list.
    server = Station()
    for name in ("Live", "Robot"):
        e.ask("station", settings={"name": name, "host": "127.0.0.1", "port": server.PORT, "mount": "/" + name.lower()},
              password=server.PASSWORD)
    e.ask("station-use", station=2, on=False)
    d.key("ctrl+shift+s", wait=0.8)
    d.key("alt+g", "End", wait=0.5)
    check(e.ask("hello")["settings"]["schedule_station"] == 2, "a station is chosen with the keyboard", e.ask("hello")["settings"])
    check(e.ask("hello")["stream"]["state"] == "off", "choosing alone does not connect")
    d.key("Escape", wait=0.5)
    d.key("ctrl+shift+d")
    d.hears("The schedule is switched on. It is being connected to Robot.")
    d.hears("You are on the air at Robot.")
    restart("Started with the computer. The schedule is on. It is being connected to Robot.")
    d.hears("You are on the air at Robot.", 30)
    check([x["id"] for x in e.ask("hello")["stream"]["stations"]] == [2], "and nowhere else", e.ask("hello")["stream"])
    check(wait_for(lambda: e.ask("hello")["air"].get("line"), 10), "the schedule plays there")
    server.end()
    d.key("ctrl+shift+s", wait=0.8)
    d.key("alt+t")
    d.hears("It does not start with the computer any more.")
    check(not os.path.exists("/tmp/home/config/autostart/sona-broadcast.desktop"), "the file is gone")


def engine_pid():
    for n in os.listdir("/proc"):
        if n.isdigit():
            try:
                with open(f"/proc/{n}/cmdline", "rb") as f:
                    if b"sona-broadcast-engine" in f.read().split(b"\0")[0]:
                        return int(n)
            except OSError:
                pass
    raise SystemExit("The engine does not run.")


if __name__ == "__main__":
    proved_private()
    {"show": show, "paste": paste, "jingles": jingles, "crash": crash, "station": station, "breaks": breaks,
     "record": record, "place": place, "schedule": schedule, "rotation": rotation, "scan": scan, "folders": folders, "mute": mute, "computer": computer}[sys.argv[2]](os.path.realpath(sys.argv[1]))
    end()
