"""The window. It shows what the sound part tells and passes on what the person
wants. It decides nothing about the show, so it can go and come back.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import os
import time

import gi

gi.require_version("Gtk", "3.0")
gi.require_version("Gdk", "3.0")
from gi.repository import Gdk, Gio, GLib, Gtk  # noqa: E402

from . import autostart, dialogs, keys, speech, words  # noqa: E402
from .clipboard import Clipboard  # noqa: E402
from .engine import PROTOCOL, Engine  # noqa: E402
from .widgets import Buttons, List, scrolled  # noqa: E402

MESSAGES = 500          # as many as the sound part keeps
SLOW = 1200             # milliseconds after which it is said that something takes a while


class Window(Gtk.ApplicationWindow):
    def __init__(self, app, with_computer=False):
        super().__init__(application=app, title="Sona Broadcast Center", default_width=980, default_height=720,
                         icon_name="sona-broadcast")
        self.order, self.position = [], 0
        self.air = {"automatic": True, "microphone": False, "jingles": []}
        self.jingles, self.settings = {}, {}
        self.stream = {"state": "off"}
        self.record_folder = ""         # where recordings go when nobody chose a folder
        self.stations = None            # the list of stations, while it is open
        self.schedule = []
        self.schedule_list = None       # the same for the schedule
        self.form = None                # the window for an entry, once something was added in it
        self.entries = {}               # the entries of the menus, by their actions
        self.folder = None              # where files were chosen last
        self.sought = ""
        self.down = set()               # keys that are held
        self.waiting = []               # for the next running order
        self.ready = False
        self.front = None               # whether the person is in this program, as the sound part knows it
        self.with_computer = with_computer      # the schedule begins as soon as there is a sound part
        self.broken = []                # when the sound part went away
        self.session = f"{os.getpid()}-{time.time()}"
        self.board = Clipboard(self)
        self.build()
        self.engine = Engine(self.told, self.lost)
        self.connect("key-press-event", self.on_key)
        self.connect("key-release-event", self.on_release)
        self.connect("focus-out-event", lambda *_a: self.down.clear())
        GLib.timeout_add(300, self.watch_front)
        self.connect("delete-event", lambda *_a: self.act_close() or True)
        self.show_all()
        self.show_buttons()
        self.order_list.grab_focus()
        self.engine.begin(self.hello)

    # ----- what it is made of -----

    def build(self):
        box = Gtk.Box(orientation=Gtk.Orientation.VERTICAL, spacing=6, margin=6)
        bar = Gtk.MenuBar()
        self.rows = {}
        self.buttons = {}
        for title, row in keys.MENUS:
            menu = Gtk.Menu()
            for action in keys.ACTIONS:
                if action.row == row:
                    self.entries[action.name] = self.entry(action)
                    menu.append(self.entries[action.name])
            top = Gtk.MenuItem(label=title, use_underline=True, submenu=menu)
            bar.append(top)
            self.rows[row] = Buttons(keys.plain(title))
            for action in keys.ACTIONS:
                if action.row == row:
                    self.rows[row].add_button(self.button(action))
        box.pack_start(bar, False, False, 0)
        self.now = Gtk.Label(xalign=0, wrap=True, selectable=False)
        box.pack_start(self.now, False, False, 0)
        box.pack_start(self.rows["show"], False, False, 0)
        self.order_list = List("Running order", several=True)
        self.order_list.connect("row-activated", lambda *_a: self.do("play"))
        self.order_list.connect("button-press-event", self.on_mouse)
        self.order_list.connect("popup-menu", self.popup)
        box.pack_start(scrolled(self.order_list), True, True, 0)
        box.pack_start(self.rows["song"], False, False, 0)
        box.pack_start(self.rows["order"], False, False, 0)
        self.jingle_list = List("Jingles")
        self.jingle_list.connect("row-activated", lambda *_a: self.do("jingle"))
        box.pack_start(scrolled(self.jingle_list, 120), False, False, 0)
        box.pack_start(self.rows["jingle"], False, False, 0)
        self.message_list = List("Messages")
        box.pack_start(scrolled(self.message_list, 90), False, False, 0)
        box.pack_start(self.rows["rest"], False, False, 0)
        self.messages = []
        self.message_number = 0
        self.show_jingles()
        self.add(box)

    def entry(self, action):
        item = Gtk.MenuItem(use_underline=True, label=f"{action.words}  ({keys.shown(action.keys[0])})")
        # After the menu has closed, so that the keyboard is back in its list.
        item.connect("activate", lambda *_a: GLib.idle_add(self.do, action.name))
        return item

    def button(self, action):
        # No letters for Alt here: those belong to the menus.
        b = Gtk.Button(label=keys.plain(action.words), tooltip_text=f"{keys.shown(action.keys[0])}. {action.about}")
        b.get_accessible().set_name(keys.plain(action.words))
        b.get_accessible().set_description(f"{keys.shown(action.keys[0])}. {action.about}")
        b.connect("clicked", lambda *_a: self.do(action.name))
        self.buttons[action.name] = b
        return b

    def show_buttons(self):
        """All buttons, or only the most important ones."""
        everything = self.settings.get("all_buttons")
        for row in self.rows.values():
            row.only([b for name, b in self.buttons.items() if b in row.all and (everything or name in keys.SIMPLE)])
        self.rename("all_buttons", "Show fewer _buttons" if everything else "Show all _buttons")

    def rename(self, name, text):
        """New words for an action that is now the other way round."""
        if self.buttons[name].get_label() != keys.plain(text):
            self.buttons[name].set_label(keys.plain(text))
            self.buttons[name].get_accessible().set_name(keys.plain(text))
            self.entries[name].set_label(f"{text}  ({keys.shown(keys.BY_NAME[name].keys[0])})")

    def popup(self, *_a):
        menu = Gtk.Menu(attach_widget=self.order_list)
        for action in keys.ACTIONS:
            if action.row == "song" or action.name in ("paste", "add", "add_folder"):
                menu.append(self.entry(action))
        menu.show_all()
        menu.popup_at_widget(self.order_list, Gdk.Gravity.CENTER, Gdk.Gravity.NORTH_WEST, None)
        menu.select_first(False)
        return True

    def on_mouse(self, _widget, event):
        if event.button == 3:
            return self.popup()
        return False

    # ----- the keyboard -----

    def part(self):
        """Where the keyboard is, as keys.py names it."""
        focus = self.get_focus()
        return "order" if focus is self.order_list else "jingles" if focus is self.jingle_list else ""

    def on_release(self, _window, event):
        self.down.discard(event.hardware_keycode)
        return False

    def on_key(self, _window, event):
        key = keys.key_of(event)
        speech.log("KEY", key)
        focus = self.get_focus()
        held = event.hardware_keycode in self.down
        self.down.add(event.hardware_keycode)
        if isinstance(focus, Gtk.Button):
            if key in ("Space", "Enter"):
                return False            # It presses the button.
            if key in ("Left", "Right"):
                for row in self.rows.values():
                    if row.step(focus, 1 if key == "Right" else -1):
                        return True
        for n, place in enumerate((self.order_list, self.jingle_list, self.message_list), 1):
            if key == f"Alt+{n}":
                place.grab_focus()
                return True
        if key == "Escape":
            if self.air.get("listening"):
                self.engine.ask("listen-stop")
                return True
            return False
        number = keys.jingle_of(key)
        if number:
            if not held:
                self.press(number)
            return True
        action = keys.find(key, self.part())
        if action is None:
            if self.part() == "order" and key.startswith("Shift+") and key[6:] in ("Up", "Down", "Home", "End", "Page_Up",
                                                                                  "Page_Down"):
                GLib.idle_add(self.tell_selected)       # when the list has done it
            return False
        if not (held and action.name in keys.ONCE):
            self.do(action.name)
        return True

    def do(self, name):
        if not self.ready and name not in ("help", "close"):
            self.say("The sound part does not run yet.")
            return False
        getattr(self, "act_" + name)()
        return False                    # for GLib.idle_add

    # ----- what is said and written -----

    def say(self, text):
        # From the window that has the keyboard: a screen reader may leave out
        # what the others say.
        speech.say(self.form or self.stations or self.schedule_list or self, text)

    def write(self, text, when=None):
        self.message_number += 1
        self.messages.append((self.message_number, f"{words.time_of_day(when)}: {text}"))
        at_end = self.message_list.current() in (None, self.message_number - 1)
        del self.messages[:-MESSAGES]
        self.message_list.fill(self.messages)
        if at_end and not self.message_list.has_focus():
            self.message_list.go(self.message_number)

    def both(self, text):
        self.write(text)
        self.say(text)

    def answered(self, then=None, said=""):
        """For the answer to a wish: what to do when it was done, and why not
        when it was not."""
        def answer(a):
            if not a.get("ok"):
                self.say(words.why(a.get("why")))
                return
            if then:
                then(a)
            if said:
                self.say(said)
        return answer

    def watch_front(self):
        """Tells the sound part whether the person is in this program, in any
        of its windows. It is asked, as no signal covers a question or a list
        of files that is open."""
        front = any(w.is_active() for w in Gtk.Window.list_toplevels())
        if self.ready and front != self.front:
            self.front = front
            self.engine.ask("front", on=front)
        return True

    # ----- what the sound part tells -----

    def hello(self, h):
        if h.get("protocol") != PROTOCOL:
            dialogs.tell(self, "Another version is running", "The show is run by another version of this program. When "
                         "nothing is on the air, close this window, wait a minute, and open it again.",
                         Gtk.MessageType.WARNING)
            self.engine.close()
            self.destroy()
            return
        self.ready, self.front = True, None
        self.watch_front()
        self.settings = h["settings"]
        self.record_folder, self.playlist_folder = h["record_folder"], h["playlist_folder"]
        self.show_buttons()
        self.show_schedule(h["schedule"])
        self.show_stream(h["stream"])
        self.show_order(h["order"])
        self.jingles = {j["key"]: j for j in h["jingles"]}
        self.show_air(h["air"])
        self.show_switches()
        self.show_jingles()
        if not self.messages:
            for n in h["notes"] or []:
                written, _said = words.note(n, self.air["automatic"])
                if written:
                    self.write(written, words.when(n["time"]))
        following = self.next_line()
        if self.order_list.current() is None or not self.broken:
            self.order_list.go(self.air.get("line") or (following["id"] if following else None))
        if self.air.get("line") or self.air.get("recording") or self.stream["state"] != "off":
            self.say(self.what_is_going_on())
        elif not self.order:
            self.say("The running order is empty. Control+N adds songs, and Control+V pastes them from the file "
                     "manager. Control+H is the help." + self.muted())
        else:
            self.say(f"{words.count(sum(1 for e in self.order[self.position:] if words.is_song(e)), 'song')} to come. Nothing is playing." + self.muted())
        if self.with_computer:
            self.with_computer = False
            self.engine.ask("schedule-start", self.answered(lambda a: self.both(
                "Started with the computer. The schedule is on." + words.schedule_air(a) if a["on"] else
                "Started with the computer. The schedule is not on, so nothing plays by itself.")))

    def told(self, event, message):
        what = message.get(event)
        if event == "order":
            self.show_order(what)
        elif event == "air":
            self.show_air(what)
        elif event == "jingles":
            self.jingles = {j["key"]: j for j in what}
            self.show_jingles()
        elif event == "settings":
            self.settings = what
            self.show_switches()
            self.show_buttons()
            self.show_schedule(self.schedule)
            self.show_stations()
        elif event == "schedule":
            self.show_schedule(what)
        elif event == "stream":
            self.show_stream(what)
        elif event == "reading":
            if not self.air["microphone"]:
                self.say(words.reading(message))
        elif event == "note":       # It comes before the running order that it changed.
            written, said = words.note(message, self.air["automatic"])
            if written:
                self.write(written, words.when(message["time"]))
            # Over an open microphone only what is urgent.
            if not said or (self.air["microphone"] and not message.get("urgent")):
                return
            if message["what"] == "started" and self.order_list.has_focus() and self.reads(message["track"]):
                # The keyboard is on this very line, which is now called
                # "Playing": the screen reader reads that by itself.
                speech.log("READ", said)
                return
            self.say(said)

    def reads(self, track):
        """Whether the keyboard is on the line that has just started."""
        e = self.line(self.order_list.current())
        following = next((x for x in self.order[self.position:] if not x.get("record")), None)
        return bool(e) and e is following and e["path"] == track["path"]

    def lost(self, why):
        self.ready = False
        self.waiting = []
        now = time.monotonic()
        self.broken = [t for t in self.broken if now - t < 60] + [now]
        if not why and len(self.broken) < 3:
            self.both("The sound part stopped, and what was playing with it. It is started again." + (
                "" if self.stream["state"] == "off" else " You are off the air. Control+B connects you again.") + (
                " It is not recorded any more." if self.air.get("recording") else ""))
            self.air = {"automatic": self.air["automatic"], "microphone": False, "jingles": []}
            self.engine.begin(self.hello)
            return
        if dialogs.ask(self, "The sound part does not run", f"{why or 'It stopped three times in a minute.'} What it "
                       "wrote about it is in .local/state/sona-broadcast/engine.log in your home folder.",
                       [(True, "_Try again"), (False, "_Close the window")], Gtk.MessageType.ERROR):
            self.broken = []
            self.engine.close()
            self.engine.begin(self.hello)
        else:
            self.destroy()

    def show_order(self, o):
        self.order, self.position = o["lines"], o["position"]
        following = self.next_line()
        self.order_list.fill([(e["id"], words.line(e, e is following)) for e in self.order])
        self.show_now()
        waiting, self.waiting = self.waiting, []
        for then in waiting:
            then()

    def show_air(self, a):
        was, self.air = self.air, a
        if was.get("jingles") != a["jingles"]:
            self.show_jingles()
        self.rename("record", "End the _recording" if a.get("recording") else "_Record")
        self.rename("talk", "Done tal_king" if a["microphone"] and not a.get("line") else "Tal_k")
        self.show_now()

    def show_jingles(self):
        self.jingle_list.fill(sorted(dialogs.jingle_lines(self.jingles, self.air["jingles"]).items()))
        if self.jingle_list.current() is None:
            self.jingle_list.go(1)

    def show_stream(self, s):
        self.stream = s
        self.rename("broadcast", "_Go on air" if s["state"] == "off" else "_Go off the air")
        self.show_now()
        self.show_stations()

    def show_stations(self):
        if self.stations:
            self.stations.fill(self.settings["stations"], self.stream)

    def show_schedule(self, schedule):
        self.schedule = schedule
        self.rename("schedule_use", "Switch the schedule " + ("_on" if self.settings.get("schedule_off") else "_off"))
        if self.schedule_list:
            self.schedule_list.fill(schedule)

    def show_switches(self):
        self.rename("mute", "_Unmute the show here" if self.settings.get("muted") else "M_ute the show here")
        self.rename("progress", "Switch the _progress beeps " + ("off" if self.settings.get("progress_beeps") else "on"))
        self.show_now()

    def show_now(self):
        self.now.set_text(self.what_is_going_on())

    # ----- looking things up -----

    def line(self, number):
        return next((e for e in self.order if e["id"] == number), None)

    def next_line(self):
        return self.order[self.position] if self.position < len(self.order) else None

    def chosen(self):
        """The selected lines of the running order, from top to bottom."""
        return [e for e in map(self.line, self.order_list.selected()) if e]

    def one(self):
        """The line the keyboard is on. Without one it is said."""
        e = self.line(self.order_list.current())
        if e is None:
            self.say("The running order is empty.")
        return e

    def muted(self):
        return " The show is muted on this computer." if self.settings.get("muted") else ""

    def what_is_going_on(self):
        song, following = self.line(self.air.get("line")), self.next_line()
        out = [words.stream(self.stream)]
        if self.air.get("recording"):
            out.append("It is being recorded.")
        if song:
            left = self.air.get("left")
            part = self.air.get("part")
            out.append(f"Playing: {words.name(song)}" + (f", now {words.name(part)}" if part else "") + (f", {words.left(left)} left." if left is not None else "."))
        else:
            out.append("Nothing is playing.")
        ahead = self.air.get("listening") or {}
        if ahead.get("part"):
            out.append(f"You are listening to {words.name(ahead['part'])}.")
        out.append(f"Next: {words.name(following)}." if following else "Nothing follows.")
        if not self.air["automatic"]:
            out.append("Automatic is off.")
        out.append("The microphone is OPEN." if self.air["microphone"] else "The microphone is closed.")
        return " ".join(out) + self.muted()

    # ----- the show -----

    def act_mute(self):
        on = not self.settings.get("muted")
        self.engine.ask("set", self.answered(said="Muted on this computer. Your stations and a recording still get the show."
                                             if on else "You hear the show again."), settings={"muted": on})

    def act_progress(self):
        on = not self.settings.get("progress_beeps")
        self.engine.ask("set", self.answered(said="Progress beeps are on. You hear them in other windows, while a song plays."
                                             if on else "Progress beeps are off."), settings={"progress_beeps": on})

    def act_broadcast(self):
        if self.stream["state"] == "on" and dialogs.ask(
                self, "Go off the air?", "Listeners will not hear you any more.",
                [(False, "_Stay on the air"), (True, "_Go off the air")]) is not True:
            return
        if self.stream["state"] != "off":
            self.engine.ask("broadcast", self.answered(lambda _a: self.both("You are off the air.")), on=False)
        elif not self.settings["stations"]:
            self.station_add("_Go on air", self.connect_station)      # the first time
        elif not any(st["use"] for st in self.settings["stations"]):
            self.say(words.why("no-station-used"))
        else:
            self.connect_station()

    def act_broadcast_checked(self):
        if self.settings["stations"]:
            self.station_broadcast()
        else:
            self.station_add("_Go on air", self.connect_station)      # the first time

    def connect_station(self):
        self.engine.ask("broadcast", self.answered(said="Connecting. Wait until you hear that you are on the air."),
                        on=True)

    def act_station(self):
        self.stations = dialogs.Stations(self)
        self.show_stations()
        self.stations.start()
        self.stations = None

    def station_add(self, button="_Save", then=None):
        got = dialogs.station(self.stations or self, button=button)
        if not got:
            return

        def added(a):
            if then:
                then()
                return
            # The settings with the new line come right after this answer.
            GLib.idle_add(lambda: self.stations and self.stations.show_new(a["station"]) and False)
            self.say("Added. It is being connected now." if a["connecting"] else "Added.")
        self.engine.ask("station", self.answered(added), settings=got[0], password=got[1])

    def station_change(self, st):
        def open_it(a):
            got = dialogs.station(self.stations or self, st, a["password"])
            if got:
                self.engine.ask("station", self.answered(lambda a: self.say(
                    "Saved. It connects again with the new settings." if a["connecting"] else "Saved.")),
                    station=st["id"], settings=got[0], password=got[1])
        # Not inside the answer: the dialog would hold up what comes after it.
        self.engine.ask("station-password", self.answered(lambda a: GLib.idle_add(lambda: open_it(a) and False)),
                        station=st["id"])

    def station_use(self, st):
        on, name = not st["use"], words.called(st)
        live = [one["id"] for one in self.stream.get("stations") or [] if one["state"] == "on"]
        if not on and st["id"] in live and dialogs.ask(
                self.stations or self, f"Stop sending to {name}?", "Its listeners will not hear you any more." + (
                    " You are on the air nowhere else." if live == [st["id"]] else " Your other stations go on."),
                [(False, "_Keep sending"), (True, "_Stop sending")]) is not True:
            self.show_stations()    # The box is checked again.
            return

        def answer(a):
            # That it is checked, or not, the screen reader says itself.
            if not a.get("ok"):
                self.show_stations()
                self.say(words.why(a.get("why")))
            elif on and a["connecting"]:
                self.say(f"{name} is being connected now.")
            elif not on and st["id"] in live:
                self.say(f"{name} does not get your show any more.")
        self.engine.ask("station-use", answer, station=st["id"], on=on)

    def station_broadcast(self):
        """To all that are checked and do not have the show yet. It never takes one off the air."""
        wanted = [st for st in self.settings["stations"] if st["use"]]
        there = {one["id"]: one["state"] for one in self.stream.get("stations") or []}
        if not wanted:
            self.say("No station is checked. Space checks the one you are on." if self.stations
                     else words.why("no-station-used"))
        elif all(there.get(st["id"]) == "on" for st in wanted):
            self.say(f"You are on the air at {words.both([words.called(st) for st in wanted])} already.")
        elif all(st["id"] in there for st in wanted):
            self.say(words.stream(self.stream))
        else:
            self.connect_station()

    def station_remove(self, st):
        name = words.called(st)
        live = any(one["id"] == st["id"] for one in self.stream.get("stations") or [])
        if dialogs.ask(self.stations or self, f"Remove {name}?", "Its address and its password are forgotten." + (
                " It is sending now: its listeners will not hear you any more." if live else ""),
                [(False, "_Keep it"), (True, "_Remove it")]) is True:
            self.engine.ask("station-remove", self.answered(said=f"{name} is removed."), station=st["id"])

    def act_schedule(self):
        self.schedule_list = dialogs.Schedule(self)
        self.schedule_list.fill(self.schedule)
        self.schedule_list.start()
        self.schedule_list = None

    def act_schedule_use(self):
        on = bool(self.settings.get("schedule_off"))

        def done(a):
            if on:
                self.both("The schedule is switched on." + words.schedule_air(a))
            else:
                n = a.get("dropped")
                self.both("The schedule is switched off." + (f" {words.count(n, 'song')} of it went out of the running order."
                                                             if n else ""))
        self.engine.ask("schedule-use", self.answered(done), on=on)

    def start_with_computer(self, on):
        try:
            autostart.switch(on)
        except OSError as e:
            self.say(f"That could not be saved: {e.strerror}")
            return
        self.show_schedule(self.schedule)
        self.say("From now on it starts with the computer." if on else "It does not start with the computer any more.")

    def schedule_station(self, number):
        # The screen reader reads the choice itself.
        self.engine.ask("set", self.answered(), settings={"schedule_station": number})

    def open_playlists(self):
        if not os.path.isdir(self.playlist_folder):
            self.say("No playlist was made yet.")
            return
        try:
            Gio.AppInfo.launch_default_for_uri(GLib.filename_to_uri(self.playlist_folder), None)
        except GLib.Error as e:
            self.say(f"The folder could not be opened: {e.message}")

    def rotation_add(self):
        self.entry_add(rotation=True)

    def ask_entry(self, *now, **more):
        """Lets the person fill in an entry."""
        got = dialogs.entry(self.schedule_list or self, *now, look=self.look_into, **more)
        if self.form:
            self.form = None
            self.engine.ask("scan-stop")
        return got

    def look_into(self, box, paths):
        """Says how many songs are in what was added to an entry, and how far it
        is while that takes a while."""
        self.form = box
        if not paths:
            self.say("That is in the list already.")
            return
        waiting = [True]

        def done(a):
            waiting[0] = False
            if self.form is box:
                self.say(words.scanned(paths, a["songs"]))

        def still():
            if waiting[0] and self.form is box:
                self.say("Scanning.")
            return False
        GLib.timeout_add(SLOW, still)
        self.engine.ask("scan", self.answered(done), paths=paths)

    def entry_add(self, rotation=False):
        got = self.ask_entry(last=self.folder, rotation=rotation)
        if not got:
            return

        def added(a):
            # The schedule with the new line comes right after this answer.
            GLib.idle_add(lambda: self.schedule_list and self.schedule_list.show_new(a["entry"]) and False)
            self.say("Added. " + words.next_entry([dict(got, on=True, every=1, name=got["name"] or "this entry")]))
        self.engine.ask("entry", self.answered(added), settings=got)

    def entry_change(self, e):
        got = self.ask_entry(e)
        if got:
            self.engine.ask("entry", self.answered(said="Saved." + (
                " " + words.next_entry([dict(got, on=True, name=got["name"] or e["name"])]) if e["on"]
                else " It is switched off.")), entry=e["id"], settings=got)

    def entry_use(self, e):
        on = not e["on"]
        self.engine.ask("entry-use", self.answered(said=f"{e['name']} is switched {'on' if on else 'off'}."),
                        entry=e["id"], on=on)

    def entry_remove(self, e):
        if dialogs.ask(self.schedule_list or self, f"Remove {e['name']} from the schedule?", "Your files stay where they are.",
                       [(False, "_Keep it"), (True, "_Remove it")]) is True:
            self.engine.ask("entry-remove", self.answered(said=f"{e['name']} is removed."), entry=e["id"])

    def act_next(self):
        self.engine.ask("next", self.answered())

    def act_stop(self):
        self.engine.ask("stop", self.answered(said="Stopped."))

    def act_stop_now(self):
        self.engine.ask("stop", self.answered(said="Stopped."), now=True)

    def act_automatic(self):
        on = not self.air["automatic"]
        self.air["automatic"] = on
        self.engine.ask("automatic", self.answered(said="Automatic on." if on else "Automatic off. Space starts each song."),
                        on=on)

    def act_microphone(self):
        # A tone says that it worked: words would go over the voice.
        on = not self.air["microphone"]

        def done(_a):
            self.write("The microphone is open." if on else "The microphone is closed.")
        self.engine.ask("microphone", self.answered(done), on=on)

    def act_talk(self):
        # Only tones, as for the microphone: words would go over the voice.
        self.engine.ask("talk", self.answered(lambda a: self.write(
            "Talk break. The microphone is open." if a["talking"] else "The talk break is over.")))

    def act_record(self):
        # The sound part says that it began, and how long it was.
        self.engine.ask("record", self.answered(), on=not self.air.get("recording"))

    def act_time_left(self):
        song = self.line(self.air.get("line"))
        if not song:
            self.say("Nothing is playing.")
        elif self.air.get("left") is None:
            self.say("This file does not say how long it is.")
        else:
            self.say(words.left(self.air["left"]))

    def act_status(self):
        self.say(self.what_is_going_on())

    def act_show_end(self):
        coming = [e for e in self.order[self.position:] if words.is_song(e)]
        breaks = sum(1 for e in self.order[self.position:] if not e["path"])
        if not coming and not self.air.get("line"):
            self.say("Nothing is playing, and nothing follows.")
            return
        total = (self.air.get("left") or 0) + sum(e.get("length", 0) for e in coming)
        unknown = [e for e in coming if not e.get("length") or e.get("missing")]
        text = f"{words.count(len(coming), 'song')} to come, {words.length(total)}, until {words.time_of_day(time.time() + total)}."
        if breaks:
            text += f" With {words.count(breaks, 'talk break')}, and what you say there comes on top."
        if unknown:
            text += f" Without {words.count(len(unknown), 'song')} that can't be read."
        self.say(text)

    # ----- one song -----

    def act_play(self):
        e = self.one()
        if e is None:
            return
        if e.get("record"):
            if e["record"].get("stop"):
                self.say(words.why("record-stops-here"))
            else:
                self.record_here(e)
        elif not self.air.get("line"):
            self.engine.ask("play", self.answered(), line=e["id"])
        elif e["id"] == self.air["line"]:
            self.say("It is playing.")
        elif e is self.next_line():
            self.say("It is the next one. Space starts it now.")
        else:
            self.engine.ask("play-next", self.answered(said=f"Next: {words.name(e)}."), line=e["id"])

    def act_play_now(self):
        e = self.one()
        if e:
            self.engine.ask("play", self.answered(), line=e["id"])

    def listen(self, start):
        if self.air.get("listening"):
            self.engine.ask("listen-stop", self.answered())
            return
        if self.part() == "jingles":
            self.engine.ask("listen", self.answered(), key=self.jingle_list.current(), **{"from": start})
            return
        e = self.one()
        if e:
            self.engine.ask("listen", self.answered(), line=e["id"], **{"from": start})

    def act_listen(self):
        self.listen(0)

    def act_listen_end(self):
        self.listen(-15)

    def act_back(self):
        self.by(-5)

    def act_forward(self):
        self.by(5)

    def by(self, seconds):
        if self.air.get("listening"):
            self.engine.ask("listen-by", self.answered(), by=seconds)

    def move(self, by):
        e = self.one()
        if e is None:
            return

        def done(_a):
            at = next((i for i, x in enumerate(self.order) if x["id"] == e["id"]), 0)
            neighbor = at + 1 if by < 0 else at - 1
            if 0 <= neighbor < len(self.order):
                self.say(f"{'Before' if by < 0 else 'After'} {self.order[neighbor]['title']}.")
        self.engine.ask("move", self.answered(lambda a: self.after_order(lambda: done(a))), line=e["id"], by=by)

    def after_order(self, then):
        """Does something when the new running order is shown. It comes right
        after the answer to what changed it."""
        self.waiting.append(then)

    def act_up(self):
        self.move(-1)

    def act_down(self):
        self.move(1)

    def act_remove(self):
        some = self.chosen()
        if not some:
            self.one()
            return
        self.engine.ask("remove", self.answered(said=f"Removed: {words.songs(some)}."), lines=[e["id"] for e in some])

    def act_select_all(self):
        if self.one():
            self.order_list.get_selection().select_all()
            self.say(f"{words.count(len(self.order), 'song')} selected.")

    def tell_selected(self):
        self.say(f"{len(self.order_list.selected())} selected")
        return False

    def act_copy(self):
        if self.part() == "jingles":
            j = self.jingles.get(self.jingle_list.current())
            some = [j] if j else []
            if not j:
                self.say(words.WHY["empty"])
                return
        else:
            some = self.chosen()
            if not some:
                self.one()
                return
        there = [e for e in some if not e.get("missing")]
        if not there:
            self.say(words.why("missing"))
        elif self.board.put([e["path"] for e in there], session=self.session):
            self.say(f"Copied: {words.songs(there)}." + (
                f" {words.count(len(some) - len(there), 'missing song')} left out." if len(there) < len(some) else ""))
        else:
            self.say("Copying did not work.")

    def act_pick_up(self):
        some = self.chosen()
        if not some:
            self.one()
        elif any(e["id"] == self.air.get("line") for e in some):
            self.say("It is playing, and stays where it is.")
        elif self.board.put([e["path"] for e in some], [e["id"] for e in some], True, self.session):
            self.say(f"Cut: {words.songs(some)}.")
        else:
            self.say("Cutting did not work.")

    def act_paste(self):
        ours, paths = self.board.take()
        if self.part() == "jingles":
            paths = [p for p in paths if os.path.isabs(p)]      # no talk breaks and the like
            if not paths:
                self.say("There is no sound to paste.")
            elif len(paths) > 1:
                self.say(f"That is {len(paths)} files. A key takes one.")
            else:
                self.put_on(self.jingle_list.current(), paths[0])
            return
        here = self.line(self.order_list.current())
        if ours and ours["cut"]:
            if ours["session"] != self.session:
                self.say("What was cut is from before. Cut it again.")
                return
            some = [e for e in map(self.line, ours["lines"]) if e]

            def done(_a):
                self.board.clear()
                self.after_order(lambda: self.order_list.go(some[0]["id"], [e["id"] for e in some]))
                self.say(f"Moved: {words.songs(some)}.")
            self.engine.ask("place", self.answered(done), lines=ours["lines"], after=here["id"] if here else 0)
        elif paths:
            self.bring(paths, here)
        else:
            self.say("There are no songs or folders to paste. Copy some in the file manager with Control+C.")

    # ----- the running order -----

    def bring(self, paths, here):
        """Adds files, folders and playlists after a line."""
        waiting = [True]

        def answer(a):
            waiting[0] = False
            if a.get("ok"):
                self.after_order(lambda: done(a))
            else:
                self.both(words.added(a))

        def done(a):
            song = self.line(a.get("first"))
            if song:
                self.order_list.go(song["id"])
            self.both(words.added(a, here, song))

        def still():
            if waiting[0]:
                self.say("Reading the files.")
            return False
        GLib.timeout_add(SLOW, still)
        self.engine.ask("add", answer, paths=paths, after=here["id"] if here else 0)

    def pick(self, title, **more):
        got = dialogs.files(self, title, self.folder, **more)
        if got:
            self.folder = os.path.dirname(got[0])
        return got

    def act_add(self):
        here = self.line(self.order_list.current())
        got = self.pick("Add songs")
        if got:
            self.bring(got, here)

    def act_talk_break(self):
        here = self.line(self.order_list.current())

        def done(a):
            new = next((i for i, e in enumerate(self.order) if e["id"] == a["first"]), 0)
            self.order_list.go(a["first"])
            before = self.order[new - 1] if new else None
            self.both("Talk break added" + (f" after {before['title']}." if before else "."))
        # A line without a file: that is a talk break.
        self.engine.ask("add", self.answered(lambda a: self.after_order(lambda: done(a))), paths=[""],
                        after=here["id"] if here else 0)

    def act_record_here(self):
        here = self.line(self.order_list.current())
        edit = here and here.get("record") and not here["record"].get("stop")
        self.record_here(here if edit else None, here)

    def act_record_stop_here(self):
        here = self.line(self.order_list.current())

        def done(a):
            at = next((i for i, e in enumerate(self.order) if e["id"] == a["first"]), 0)
            self.order_list.go(a["first"])
            self.both("Added. The recording stops " + (f"after {self.order[at - 1]['title']}." if at else "there."))
        self.engine.ask("record-here", self.answered(lambda a: self.after_order(lambda: done(a))), settings={"stop": True},
                        after=here["id"] if here else 0)

    def record_here(self, place, here=None):
        """A place where a recording starts: another name for one, or a new one
        before a line."""
        got = dialogs.record_here(self, place and place["record"], self.settings["record_folder"] or self.record_folder)
        if got is None:
            return

        def done(a):
            at = next((i for i, e in enumerate(self.order) if e["id"] == a["first"]), None)
            if at is None:
                return
            self.order_list.go(a["first"])
            following = next((e for e in self.order[at + 1:] if not e.get("record")), None)
            what = self.order[at]["record"]["name"] or "A recording"
            where = f"before {following['title']}" if following else "before what you add after it"
            self.both(f"{'Saved' if place else 'Added'}. {what} starts {where}.")
        self.engine.ask("record-here", self.answered(lambda a: self.after_order(lambda: done(a))), settings=got,
                        line=place["id"] if place else 0, before=here["id"] if here else 0)

    def act_add_folder(self):
        here = self.line(self.order_list.current())
        got = self.pick("Add all songs of a folder", folder=True)
        if got:
            self.bring(got, here)

    def act_open(self):
        got = self.pick("Open a running order", kinds=dialogs.PLAYLISTS + dialogs.SHEETS, several=False, button="_Open")
        if not got:
            return
        replace = True
        if self.order:
            replace = dialogs.ask(self, "What should happen to the songs that are here?",
                                  "The song that is playing stays in any case.",
                                  [(True, "_Replace them"), (False, "_Keep them, and add the others")])
            if replace is None:
                return
        here = self.line(self.order_list.current())

        def done(a):
            song = self.line(a.get("first"))
            if song:
                self.order_list.go(song["id"])
            self.both(words.added(a, None if replace else here, song))
        self.engine.ask("open", lambda a: self.after_order(lambda: done(a)) if a.get("ok") else self.both(words.added(a)), path=got[0], replace=replace,
                        after=here["id"] if here else 0)

    def act_save(self):
        if not self.order:
            self.say("The running order is empty.")
            return
        path = dialogs.save_as(self, self.folder)
        if path:
            self.folder = os.path.dirname(path)
            self.engine.ask("save", self.answered(said=f"Saved as {os.path.basename(path)}."), path=path)

    def act_clear(self):
        if not self.order:
            self.say("The running order is empty.")
            return
        self.engine.ask("clear", self.answered(said="Emptied. Control+Z brings it back."))

    def act_undo(self):
        self.engine.ask("undo", self.answered(lambda a: self.say(words.UNDONE.get(a["what"], "Undone."))))

    def act_find(self):
        if self.one() is None:
            return
        got = dialogs.find(self, self.sought)
        if not got:
            return
        self.sought = got
        wanted = got.casefold().split()
        now = self.order_list.current()
        at = next((i for i, e in enumerate(self.order) if e["id"] == now), -1)
        for e in self.order[at + 1:] + self.order[:at + 1]:
            text = f"{e['title']} {e.get('artist', '')}".casefold()
            if all(w in text for w in wanted):
                self.order_list.grab_focus()
                self.order_list.go(e["id"])
                return
        self.say(f"No song with {got}.")

    def act_on_air(self):
        e = self.line(self.air.get("line")) or self.next_line()
        if e is None:
            self.say("Nothing is playing, and nothing follows.")
            return
        self.order_list.grab_focus()
        self.order_list.go(e["id"])

    # ----- the jingles -----

    def press(self, number):
        # What it is called is not said over it: the person hears it.
        if self.ready:
            self.engine.ask("jingle", self.answered(), key=number)
        else:
            self.say("The sound part does not run yet.")

    def act_jingle(self):
        self.press(self.jingle_list.current())

    def put_on(self, number, path):
        self.engine.ask("set-jingle", self.answered(
            said=f"{words.key_name(number)}: {os.path.splitext(os.path.basename(path))[0]}."), key=number, path=path)

    def act_choose_jingle(self):
        number = self.jingle_list.current()
        got = self.pick(f"A sound for {words.key_name(number)}", kinds=dialogs.SOUNDS, several=False, button="_Choose")
        if got:
            self.put_on(number, got[0])

    def act_clear_jingle(self):
        number = self.jingle_list.current()
        if number not in self.jingles:
            self.say(f"{words.key_name(number)} is empty.")
            return
        self.engine.ask("set-jingle", self.answered(said=f"{words.key_name(number)} is empty now."), key=number, path="")

    def act_to_key(self):
        e = self.one()
        if e is None:
            return
        if not words.is_song(e):
            self.say(words.why("talk-break" if not e.get("record") else
                               "record-stops-here" if e["record"].get("stop") else "record-here"))
            return
        number = dialogs.key(self, e["title"], dialogs.jingle_lines(self.jingles, ()))
        if number:
            self.put_on(number, e["path"])

    # ----- the rest -----

    def act_settings(self):
        def show(a):
            got = dialogs.settings(self, self.settings, a, self.record_folder)
            if got is not None:
                self.engine.ask("set", self.answered(said="Saved."), settings=got)
        self.engine.ask("devices", self.answered(show))

    def act_all_buttons(self):
        on = not self.settings.get("all_buttons")
        self.engine.ask("set", self.answered(said="All buttons are shown." if on else
                                             "Only the most important buttons are shown. The menus have everything."),
                        settings={"all_buttons": on})

    def act_help(self):
        dialogs.show_help(self)

    def act_close(self):
        on = self.ready and not self.settings.get("schedule_off") and any(e["on"] for e in self.schedule)
        if self.ready and (self.air.get("line") or self.air["microphone"] or self.air["jingles"]
                           or self.air.get("recording") or self.stream["state"] != "off"):
            stop = "_Stop the show" + ("" if self.stream["state"] == "off" else " and go off the air")
            what = dialogs.ask(self, "The show is still running", "It can go on without this window. Open Sona Broadcast "
                               "Center again to come back to it. The microphone is closed in any case." + (
                                   " The recording goes on too, until you end it or stop the show."
                                   if self.air.get("recording") else ""),
                               [("on", "_Let the show go on")] + (
                                   [("stop", stop + ", and keep the schedule"), ("quit", "Stop the schedule _too")] if on
                                   else [("stop", stop)]))
        elif on:
            what = dialogs.ask(self, "The schedule is switched on", words.next_entry(self.schedule) + " It can play without "
                               "this window.", [("on", "_Keep the schedule running"),
                                                ("quit", "_Stop it until I open this program again")])
        else:
            what = "on"
        if what is None:
            return
        if self.ready:
            if self.air["microphone"]:
                self.engine.ask("microphone", on=False)
            if what in ("stop", "quit"):
                self.engine.ask("stop")
                if self.air.get("recording"):
                    self.engine.ask("record", on=False)
                self.engine.ask("broadcast", on=False)
            self.engine.ask("quit" if what == "quit" else "bye")
        self.engine.lost = lambda _why: None
        self.engine.close()
        self.destroy()
