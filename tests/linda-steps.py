# What Linda says in the window, step by step, in a hidden Sona computer.
#
# This runs in Sona's own test machine: in Sona's flake.nix, a test like
# sona-mud-keys-test with this program, xdotool and some songs in
# share/radio-songs added to environment.systemPackages. It prints a line
# "LINDA [step] keys -> words" for each step. A person or an AI helper reads
# them: whether something is said well is not a thing to compare by machine.
# Run it after every change of what is said, of a key or of a widget.
# Songs are in share/radio-songs (four of 90 seconds, one of them "Amber Morning") and
# share/short-songs (two of 14 seconds).
# January 2, 2027: it found that a folder that is a link was taken for empty.
# December 27, 2026: it found that letters alone never arrive while a list has
# the keyboard (Linda goes to the line that begins with them), and that a name
# given to a combo box hides its value.

import datetime
import re
import time

# The test machine gives these.
machine, start_all = globals()["machine"], globals()["start_all"]

LOG = "/home/sona/.local/state/linda/nvda.log"
WORK = "/tmp/mud-keys-test"
MUD_LOG = WORK + "/mud.log"
GAME_LOG = WORK + "/game.log"
PORT = 47123
RESULTS = []


def secs(n):
    return datetime.timedelta(seconds=n)


def person(command):
    return "sona-test-as " + "'" + command.replace("'", "'\\''") + "'"


def run(command, timeout=60):
    return machine.succeed(person(command), timeout=secs(timeout))


def background(command):
    machine.execute(person(command) + " >/dev/null 2>&1 &")


def size(path):
    return int(machine.execute(f"stat -c %s {path} 2>/dev/null || echo 0")[1].strip() or 0)


def since(path, start):
    return machine.execute(f"tail -c +{start + 1} {path} 2>/dev/null || true")[1]


def press(*keys, pause=0.5):
    for k in keys:
        machine.send_key(k, log=False)
        time.sleep(pause)


def type_words(words):
    for letter in words:
        press("spc" if letter == " " else letter, pause=0.25)


def spoken(start):
    said_now = []
    for line in since(LOG, start).splitlines():
        if line.startswith("Speaking ["):
            said_now.extend(re.findall(r"'((?:[^'\\]|\\.)*)'|\"((?:[^\"\\]|\\.)*)\"", line))
    return " | ".join(a or b for a, b in said_now if not re.fullmatch(r"[a-z]{2,3}_[A-Z]{2}", a or b))


def linda_said(start, *words, timeout=15):
    deadline = time.time() + timeout
    text = ""
    while time.time() < deadline:
        text = spoken(start)
        if text and all(w.lower() in text.lower() for w in words):
            return text
        time.sleep(0.4)
    missing = [w for w in words if w.lower() not in text.lower()]
    raise AssertionError(f"Linda did not say {missing or 'anything'}; it said: {text or 'nothing'}")



def step(name, *keys, wait=2.5, pause=0.6):
    start = size(LOG)
    press(*keys, pause=pause)
    time.sleep(wait)
    print(f"LINDA [{name}] {' '.join(keys)} -> {spoken(start) or 'NOTHING'}", flush=True)

def shot(n):
    machine.screenshot(n)



def add_folder(name):
    """A folder in Music, with the keyboard alone. Small letters only."""
    step("add a folder", "ctrl-shift-n", wait=3)
    press(*("slash" if c == "/" else c for c in "/home/sona/adds/" + name), pause=0.25)
    step("the folder is typed", "ret", wait=4)


start_all()
machine.wait_for_unit("multi-user.target")
machine.wait_for_x()
machine.wait_until_succeeds("pgrep -u sona -f 'bin/[.]?sona-session'", timeout=secs(180))
machine.wait_until_succeeds("pgrep -u sona -f 'bin/[.]?marco'", timeout=secs(180))
machine.wait_until_succeeds(person("linda -k"), timeout=secs(240))
machine.wait_for_file("/home/sona/.Xauthority")
machine.succeed("xauth merge /home/sona/.Xauthority")
machine.wait_for_window("Sona tour", timeout=secs(240))
time.sleep(15)

press("esc")
time.sleep(3)
background("linda --debug-logging")
machine.wait_until_succeeds(f"grep -q 'Speaking \\[' {LOG}", timeout=secs(120))
time.sleep(5)
run("mkdir -p ~/adds/moved && ln -s ~/Music/Show ~/adds/show && ln -s ~/Music/Short ~/adds/short")
run("mkdir -p ~/Music/Show && cp /run/current-system/sw/share/radio-songs/* ~/Music/Show/ && chmod -R u+w ~/Music/Show")
start = size(LOG)
background("sona-broadcast")
time.sleep(8)
print("LINDA [opens] ->", spoken(start), flush=True)
shot("open")
step("paste with nothing", "ctrl-v")
start = size(LOG)
background("sona-files ~/Music/Show")
time.sleep(7)
print("LINDA [file manager] ->", spoken(start), flush=True)
step("file manager select all", "ctrl-a")
step("file manager copy", "ctrl-c")
step("alt tab", "alt-tab", wait=3)
step("paste", "ctrl-v", wait=4)
shot("pasted")
if "Amber" not in spoken(0):        # the steps below need songs in any case
    add_folder("show")
step("down", "down")
step("down", "down")
step("up", "up")
step("home", "home")
step("extend", "shift-down")
step("home", "home")
step("space starts", "spc", wait=4)
step("what is going on", "ctrl-i", wait=5)
step("time left", "ctrl-t")
step("mic on", "ctrl-m", wait=4)
step("down while mic is open", "down")
step("mic off", "ctrl-m")
step("move down", "alt-down", wait=3)
step("cut", "ctrl-x")
step("end", "end")
step("paste the cut one", "ctrl-v", wait=3)
step("delete", "delete", wait=3)
step("undo", "ctrl-z", wait=3)
step("tab to the song buttons", "tab")
step("right", "right")
step("right", "right")
step("tab", "tab")
step("tab", "tab")
step("jingles down", "down")
step("messages", "alt-3")
step("messages up", "up")
step("running order again", "alt-1")
step("listen ahead", "ctrl-l", wait=4)
step("stop listening", "esc")
step("home", "home")
step("a letter goes to a song", "d")
step("play now", "ctrl-ret", wait=4)
step("find", "ctrl-f")
step("find typed", "r", "i", "v", "e", "r", "ret", wait=3, pause=0.2)
step("menu", "alt-s", wait=3)
step("menu down", "down")
step("menu closes", "esc", "esc")
step("menu key", "compose", wait=3)
step("menu closes", "esc")
step("settings", "ctrl-comma", wait=4)
shot("settings")
step("settings tab", "tab")
step("settings tab", "tab")
step("settings tab", "tab")
step("settings tab", "tab")
step("settings up", "up")
step("settings close", "esc")
step("help", "ctrl-h", wait=4)
step("help down", "down")
step("help close", "esc")
step("end of show", "ctrl-e", wait=4)
step("next song", "spc", wait=4)
step("stop", "ctrl-backspace", wait=3)
step("clear", "ctrl-delete", wait=3)


def during(name, seconds):
    """What is said by itself, with no key pressed."""
    start = size(LOG)
    time.sleep(seconds)
    print(f"LINDA [{name}] (no key) -> {spoken(start) or 'NOTHING'}", flush=True)


# A playlist that starts its own recording.
run("mkdir -p ~/Music/Short && cp /run/current-system/sw/share/short-songs/* ~/Music/Short/ && chmod -R u+w ~/Music/Short")
add_folder("short")
step("record before the first song", "home", "ctrl-shift-r", wait=5)
shot("record-here")
step("the folder of the recording", "tab", wait=3)
step("back to the name", "shift-tab", wait=3)
step("the name, and add", "f", "r", "i", "d", "a", "y", "ret", wait=5)
step("down from the place", "down")
step("up to the place", "up")
step("enter changes it", "ret", wait=4)
step("it stays as it was", "esc", wait=3)
step("a talk break after it", "ctrl-k", wait=4)
step("the break is taken back", "ctrl-z", wait=4)
step("stop the recording after the first song", "home", "down", "ctrl-shift-f", wait=4)
step("enter on that place", "ret", wait=3)
step("the playlist starts", "home", "spc", wait=6)
during("the named recording stops by itself", 14)
step("stop", "ctrl-backspace", wait=3)
step("empty", "ctrl-delete", wait=3)
print(machine.execute("ls -l '/home/sona/Music/Sona Broadcasts'; cat /home/sona/Music/Sona*/*.cue")[1], flush=True)
run("rm ~/Music/Sona*/friday.*")
# Very many songs: how far it is, in the running order and in a rotation.
run("mkdir ~/adds/many && cp ~/Music/Short/First*.mp3 ~/adds/many/a.mp3 && cd ~/adds/many && for n in $(seq 1999); do ln a.mp3 $n.mp3; done")
add_folder("many")
during("many songs come into the running order", 50)
step("empty", "ctrl-delete", wait=3)
step("the schedule", "ctrl-shift-s", wait=3)
step("a new rotation", "ctrl-shift-n", wait=3)
step("a folder", "alt-f", wait=4)
press(*("slash" if c == "/" else c for c in "/home/sona/adds/many"), pause=0.25)
step("many songs come into the rotation", "ret", wait=6)
step("the rotation is not wanted", "esc", wait=3)
step("the schedule closes", "esc", wait=3)
run("rm -r ~/adds/many")
# The schedule goes on the air by itself. No server answers there.
step("the stations", "ctrl-shift-b", wait=3)
step("a new station", "ctrl-n", wait=3)
type_words("localhost")
press("alt-w")
type_words("hush")
press("alt-n")
type_words("robot")
step("the name in the list", "alt-l", wait=3)
type_words("mine")
step("the station is added", "ret", wait=4)
# The list of check boxes: one stop for Tab, and the arrow keys go through it.
step("a second station", "ctrl-n", wait=3)
type_words("localhost")
press("alt-w")
type_words("hush")
press("alt-n")
type_words("second")
step("the second is added", "ret", wait=4)
step("one up", "up", wait=3)
step("one down", "down", wait=3)
step("the second is not checked", "spc", wait=3)
step("and checked", "spc", wait=3)
step("and not checked", "spc", wait=3)
step("the next stop for Tab", "tab", wait=3)
step("back to the list", "shift-tab", wait=3)
step("the first is not checked", "up", "spc", wait=3)
step("the button, with nothing checked", "alt-b", wait=4)
step("the first is checked", "esc", "ctrl-shift-b", "home", "spc", wait=3)
shot("stations")
step("the button goes on the air", "alt-b", wait=8)
step("the stations close", "esc", wait=3)
step("the key, while it connects", "ctrl-shift-g", wait=4)
step("off the air", "ctrl-b", wait=4)
step("the key goes on the air", "ctrl-shift-g", wait=8)
step("off the air again", "ctrl-b", wait=4)
step("the schedule", "ctrl-shift-s", wait=3)
step("a new entry", "ctrl-n", wait=3)
type_words("news")
step("a folder", "alt-f", wait=4)
press(*("slash" if c == "/" else c for c in "/home/sona/adds/short"), pause=0.25)
step("the folder is typed", "ret", wait=4)
step("the entry is saved", "alt-s", wait=4)
step("where it goes on the air", "alt-g", wait=3)
step("every station", "down", wait=3)
step("one station", "down", wait=3)
shot("schedule-station")
step("the schedule closes", "esc", wait=3)
step("the schedule off", "ctrl-shift-d", wait=4)
step("the schedule on, and on the air", "ctrl-shift-d", wait=10)
step("off the air", "ctrl-b", wait=4)
step("the schedule", "ctrl-shift-s", wait=3)
step("no station", "alt-g", "home", wait=3)
step("the entry goes", "alt-r", wait=3)
step("yes", "alt-r", wait=3)
step("the schedule closes", "esc", wait=3)
# Recording, and the titles when the recording plays.
add_folder("short")
step("record", "ctrl-r", wait=3)
step("starts", "home", "spc", wait=3)
step("what is going on while it records", "ctrl-i", wait=5)
during("the second song comes", 14)
step("end of the recording", "ctrl-r", wait=5)
step("stop", "ctrl-backspace", wait=3)
step("empty", "ctrl-delete", wait=3)
print(machine.execute("ls -l '/home/sona/Music/Sona Broadcasts'; cat /home/sona/Music/Sona*/*.cue")[1], flush=True)
# The recording goes elsewhere, and its cue sheet stays where it was.
run("mv ~/Music/Sona*/*.mp3 ~/adds/moved/")
add_folder("moved")
step("the recording plays", "home", "spc", wait=4)
during("the second title of the recording", 14)
step("what is going on in the recording", "ctrl-i", wait=5)
step("stop", "ctrl-backspace", wait=3)

# The schedule.
step("the schedule, empty", "ctrl-shift-s", wait=3)
shot("schedule-empty")
step("a new entry", "ctrl-n", wait=3)
type_words("morning")
for n in range(14):
    step(f"entry tab {n + 1}", "tab", wait=2)
shot("entry")
step("the time", "alt-t")
step("the days", "alt-d")
step("days down", "down")
step("how much", "alt-e")
step("how much down", "down")
step("save with nothing in it", "alt-s", wait=3)
step("that message closes", "ret")
step("add a folder", "alt-f", wait=4)
type_words("/home/sona")
step("folder typed", "slash", "shift-m", "u", "s", "i", "c", "slash", "shift-s", "h", "o", "r", "t", "ret", wait=4, pause=0.3)
step("save", "alt-s", wait=5)
shot("schedule")
step("switch it off", "spc")
step("switch it on", "spc")
step("up in the schedule", "up")
step("change it", "ret", wait=3)
step("do not change it", "esc", wait=3)
step("remove it, asks", "delete", wait=3)
step("keep it", "alt-k", wait=3)
# A rotation with a playlist for each hour.
step("a new rotation", "ctrl-shift-n", wait=3)
type_words("station")
for n in range(12):
    step(f"rotation tab {n + 1}", "tab", wait=2)
step("how often a new playlist", "alt-v")
step("every 2 hours", "down")
step("every hour", "up")
step("not all day", "alt-l")
step("from", "alt-t")
step("until", "alt-u")
step("all day again", "alt-l")
step("the time of the year", "alt-y")
step("only some months", "down")
step("a month", "tab")
step("from one date to another", "alt-y", "down")
step("the first day", "tab")
step("the last day", "tab")
shot("dates")
step("the whole year", "alt-y", "up", "up")
shot("rotation")
step("a folder", "alt-f", wait=4)
press(*("slash" if c == "/" else c for c in "/home/sona/adds/short"), pause=0.25)
step("the folder is typed", "ret", wait=4)
start = size(LOG)
press("alt-s")
time.sleep(12)
print(f"LINDA [save the rotation] alt-s -> {spoken(start)}", flush=True)
shot("with-rotation")
step("switch the schedule off", "ctrl-shift-d", wait=4)
step("and on", "ctrl-shift-d", wait=8)
step("the switch", "alt-n", wait=3)
step("and on with it", "alt-n", wait=8)
# A new song in the folder: Linda says it by herself.
run("cp /run/current-system/sw/share/radio-songs/River*.mp3 ~/adds/short/")
during("a new song in the folder of the rotation", 110)
print(machine.execute("ls '/home/sona/Music/Sona Broadcast Playlists/station' | head -30")[1], flush=True)
step("start with the computer", "alt-t", wait=4)
shot("computer")
step("the schedule closes", "esc", wait=3)
step("mute", "ctrl-shift-m", wait=4)
step("what is going on, muted", "ctrl-i", wait=6)
step("hear it again", "ctrl-shift-m", wait=3)
step("no progress beeps", "ctrl-shift-p", wait=3)
step("progress beeps", "ctrl-shift-p", wait=4)
# The computer is really started again.
machine.shutdown()
machine.start()
machine.wait_for_unit("multi-user.target")
machine.wait_until_succeeds("pgrep -u sona -f 'bin/[.]?marco'", timeout=secs(180))
machine.wait_until_succeeds("pgrep -u sona -f sona-broadcast-engine", timeout=secs(120))
machine.wait_until_succeeds(person("linda -k"), timeout=secs(240))
time.sleep(20)
machine.succeed("xauth merge /home/sona/.Xauthority")
print("PLAYS", machine.execute(person("pactl list sink-inputs | grep -i media.name"))[1], flush=True)
shot("after-restart")
background("linda --debug-logging")
time.sleep(15)
step("to the program", "alt-tab", wait=4)
step("what is going on after the restart", "ctrl-i", wait=7)
step("the messages", "alt-3", "end", wait=3)
for n in range(5):
    step(f"message before, {n + 1}", "up", wait=4)
step("stop what the rotation plays", "ctrl-backspace", wait=3)

step("close, asks about the schedule", "ctrl-q", wait=4)
step("its buttons", "tab")
print(machine.execute("cat /home/sona/.local/state/sona-broadcast/engine.log; journalctl -b --no-pager | grep -iE 'sona-broadcast|Traceback' | tail -20")[1], flush=True)
