"""The windows that open over the show: questions, files, the settings, the help.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import os
import urllib.parse

import gi

gi.require_version("Atk", "1.0")
gi.require_version("Gdk", "3.0")
gi.require_version("Gtk", "3.0")
from gi.repository import Atk, Gdk, GLib, Gtk  # noqa: E402

from . import autostart, keys, words  # noqa: E402
from .widgets import Checks, List, scrolled  # noqa: E402

SOUNDS = ("mp3", "mp2", "flac", "ogg", "oga", "opus", "wav", "m4a", "m4b", "aac", "wma", "ape", "wv", "aiff", "aif")
PLAYLISTS = ("m3u8", "m3u")
SHEETS = ("cue",)        # of recordings


def ask(window, title, text, answers, kind=Gtk.MessageType.QUESTION):
    """A question with some answers, [(answer, words)]. The first one is what
    Enter does. Escape gives None."""
    box = Gtk.MessageDialog(transient_for=window, modal=True, message_type=kind, text=title, secondary_text=text)
    box.set_title(title)
    for n, (_answer, label) in enumerate(answers):
        box.add_button(label, n)
    box.set_default_response(0)
    got = box.run()
    box.destroy()
    return answers[got][0] if 0 <= got < len(answers) else None


def tell(window, title, text, kind=Gtk.MessageType.INFO):
    ask(window, title, text, [(None, "_Close")], kind)


def _music():
    return GLib.get_user_special_dir(GLib.UserDirectory.DIRECTORY_MUSIC) or os.path.expanduser("~")


def files(window, title, last, kinds=SOUNDS + PLAYLISTS + SHEETS, folder=False, several=True, button="_Add"):
    """Lets the person choose files, or folders. last is where they were before."""
    box = Gtk.FileChooserDialog(
        title=title, transient_for=window, modal=True, select_multiple=several,
        action=Gtk.FileChooserAction.SELECT_FOLDER if folder else Gtk.FileChooserAction.OPEN)
    box.add_buttons("_Cancel", Gtk.ResponseType.CANCEL, button, Gtk.ResponseType.OK)
    box.set_default_response(Gtk.ResponseType.OK)
    box.set_current_folder(last if last and os.path.isdir(last) else _music())
    if not folder:
        for name, wanted in (("Sounds and playlists" if len(kinds) > len(SOUNDS) else "Files that fit", kinds),
                             ("All files", None)):
            some = Gtk.FileFilter()
            some.set_name(name)
            for k in wanted or ("*",):
                # Endings are written in both ways.
                some.add_pattern("*" if k == "*" else "*." + "".join(f"[{c.lower()}{c.upper()}]" for c in k))
            box.add_filter(some)
    got = box.get_filenames() if box.run() == Gtk.ResponseType.OK else []
    box.destroy()
    return got


def save_as(window, last):
    box = Gtk.FileChooserDialog(title="Save the running order", transient_for=window, modal=True,
                                action=Gtk.FileChooserAction.SAVE, do_overwrite_confirmation=True)
    box.add_buttons("_Cancel", Gtk.ResponseType.CANCEL, "_Save", Gtk.ResponseType.OK)
    box.set_default_response(Gtk.ResponseType.OK)
    box.set_current_folder(last if last and os.path.isdir(last) else _music())
    box.set_current_name(GLib.DateTime.new_now_local().format("Show %Y-%m-%d.m3u8"))
    got = box.get_filename() if box.run() == Gtk.ResponseType.OK else None
    box.destroy()
    if got and not got.lower().endswith(tuple("." + p for p in PLAYLISTS)):
        got += ".m3u8"
    return got


def _form(window, title, button):
    box = Gtk.Dialog(title=title, transient_for=window, modal=True)
    box.add_buttons("_Cancel", Gtk.ResponseType.CANCEL, button, Gtk.ResponseType.OK)
    box.set_default_response(Gtk.ResponseType.OK)
    grid = Gtk.Grid(row_spacing=8, column_spacing=12, margin=12)
    box.get_content_area().pack_start(grid, True, True, 0)
    return box, grid


def _row(grid, n, label, widget):
    text = Gtk.Label(label=label, use_underline=True, xalign=0, mnemonic_widget=widget)
    # The label is the name of its field. Said for itself, all labels would be
    # read one after the other as the dialog opens.
    text.get_accessible().set_role(Atk.Role.REDUNDANT_OBJECT)
    grid.attach(text, 0, n, 1, 1)
    widget.set_hexpand(True)
    grid.attach(widget, 1, n, 1, 1)


def find(window, before):
    """The words to look for, or None."""
    box, grid = _form(window, "Find a song", "_Find")
    entry = Gtk.Entry(text=before, activates_default=True)
    _row(grid, 0, "_Words in the title or the artist", entry)
    box.show_all()
    got = entry.get_text().strip() if box.run() == Gtk.ResponseType.OK else None
    box.destroy()
    return got


def key(window, song, lines):
    """The jingle key to put a sound on, 1 to 24, or None. lines says what is on
    each of them."""
    box, grid = _form(window, f"Put {song} on a jingle key", "_Put it there")
    choice = Gtk.ComboBoxText()
    for n in range(1, 25):
        choice.append(str(n), lines[n])
    choice.set_active(next((n - 1 for n in range(1, 25) if lines[n].endswith(": empty")), 0))
    _row(grid, 0, "_Key", choice)
    box.show_all()
    got = int(choice.get_active_id()) if box.run() == Gtk.ResponseType.OK else None
    box.destroy()
    return got


NUMBERS = [     # the setting, its words, the highest value, the step
    ("overlap", "Seconds the next song starts before the last one is _over", 15, 0.5),
    ("fade", "Seconds a song takes to _fade out when it is stopped", 15, 0.5),
    ("under_voice", "How loud the music stays while you _talk, in percent", 100, 5),
    ("end_warning", "_Beep this many seconds before a song ends, 0 for never", 120, 5),
    ("progress_seconds", "Seconds between the _progress beeps, 1 to 60", 60, 1),
    ("mic_reminder", "Remind me of an open _microphone after this many seconds, 0 for never", 3600, 30),
    ("keep_playlists", "_Days until a playlist made for an hour is deleted, 0 for never", 365, 1),
]


RECORDINGS = [("mp3-128", "MP3, 128 kilobits, small"), ("mp3-192", "MP3, 192 kilobits, good"),
              ("mp3-320", "MP3, 320 kilobits, very good"), ("flac", "FLAC, loses nothing, large")]


def record_here(window, now, usual):
    """The name and the folder of a recording that starts in the running order.
    now is what they are, or None for a new one. Gives back both, or None."""
    box, grid = _form(window, "Start recording here", "_Save" if now else "_Add")
    now = now or {"name": "", "folder": ""}
    name = Gtk.Entry(text=now["name"], activates_default=True)
    hint = "Without a name it is called after the day and the time. The cue sheet gets the same name, in the same folder."
    name.get_accessible().set_description(hint)
    _row(grid, 0, "_Name of the recording", name)
    folder = _folder_button(window, now["folder"], usual)
    _row(grid, 1, "_Folder", folder)
    text = Gtk.Label(label=hint, wrap=True, max_width_chars=50, xalign=0)
    text.get_accessible().set_role(Atk.Role.REDUNDANT_OBJECT)     # It is read with the name.
    grid.attach(text, 0, 2, 2, 1)
    box.show_all()
    got = {"name": name.get_text().strip(), "folder": folder.folder} if box.run() == Gtk.ResponseType.OK else None
    box.destroy()
    return got


def _folder_button(window, folder, usual):
    """A button that says the folder for recordings, and lets the person choose
    another one. Its folder is in .folder; "" is the usual one."""
    button = Gtk.Button()
    button.folder = folder

    def show():
        button.set_label(button.folder or usual)
        button.get_accessible().set_name(f"Folder for recordings: {button.folder or usual}")

    def choose(_button):
        got = files(window, "The folder for recordings", button.folder or usual, folder=True, several=False,
                    button="_Choose")
        if got:
            button.folder = "" if got[0] == usual else got[0]
            show()
    button.connect("clicked", choose)
    show()
    return button


def settings(window, now, devices, record_folder=""):
    """Changes the settings. Gives back the new ones, or None."""
    box, grid = _form(window, "Settings", "_Save")
    outputs, microphones = devices["outputs"], devices["microphones"]
    choices = {}
    row = 0
    for name, label, some, empty in (
            ("hear_on", "You _hear the show on", outputs, "The computer's usual output"),
            ("listen_on", "You _listen ahead on", outputs, "The computer's usual output"),
            ("microphone", "Your mi_crophone", microphones, "The computer's usual microphone"),
            ("also_to", "The finished show _also goes to", outputs, "Nowhere else")):
        choice = Gtk.ComboBoxText()
        choice.append("", empty)
        for d in some:
            choice.append(d["name"], d["label"])
        if now[name] and now[name] not in [d["name"] for d in some]:
            choice.append(now[name], f"{now[name]}, not connected now")
        choice.set_active_id(now[name])
        choices[name] = choice
        _row(grid, row, label, choice)
        row += 1
    numbers = {}
    for name, label, most, step in NUMBERS:
        number = Gtk.SpinButton.new_with_range(0, most, step)
        number.set_digits(1 if step < 1 else 0)
        number.set_value(now[name])
        number.set_activates_default(True)
        numbers[name] = number
        _row(grid, row, label, number)
        row += 1
    own = Gtk.CheckButton(label="Hear my _own voice in the headphones", use_underline=True, active=now["hear_mic"])
    grid.attach(own, 0, row, 2, 1)
    where = _folder_button(box, now["record_folder"], record_folder)
    _row(grid, row + 1, "_Recordings go into the folder", where)
    kind = Gtk.ComboBoxText()
    for name, label in RECORDINGS:
        kind.append(name, label)
    kind.set_active_id(now["record_as"])
    _row(grid, row + 2, "_Kind of recording", kind)
    each = Gtk.CheckButton(label="Record e_very show by itself while I am on the air", use_underline=True,
                           active=now["record_on_air"])
    grid.attach(each, 0, row + 3, 2, 1)
    box.show_all()
    choices["hear_on"].grab_focus()
    got = None
    if box.run() == Gtk.ResponseType.OK:
        got = {name: c.get_active_id() or "" for name, c in choices.items()}
        for name, number in numbers.items():
            number.update()     # what was typed and not yet taken
            got[name] = number.get_value()
        got["hear_mic"] = own.get_active()
        got.update(record_folder=where.folder, record_as=kind.get_active_id(), record_on_air=each.get_active())
    box.destroy()
    return got


FORMATS = [("mp3", "MP3, plays everywhere"), ("aac", "AAC"), ("opus", "Opus, sends no song titles")]
BITRATES = (64, 96, 128, 160, 192, 256, 320)


def address(typed, port, mount, https):
    """What was typed as the server, taken apart when it is a whole address:
    (server, port, mount point, encrypted)."""
    typed = typed.strip()
    if "://" not in typed:
        name, colon, number = typed.rpartition(":")
        slash, _, rest = number.partition("/")
        if colon and ":" not in name and slash.isdigit() and 0 < int(slash) < 65536:
            return name, int(slash), "/" + rest if rest else mount, https
        return typed.rstrip("/"), port, mount, https
    u = urllib.parse.urlsplit(typed)
    https = u.scheme == "https"
    try:
        port = u.port or (443 if https else port)
    except ValueError:
        pass
    return u.hostname or "", port, urllib.parse.unquote(u.path) or mount, https


NEW = {"host": "", "port": 8000, "mount": "/", "user": "source", "label": "", "name": "", "format": "mp3", "bitrate": 128, "https": False}


def station(window, now=None, password="", button="_Save"):
    """A new station, or the one in now. Gives (settings, password), or None."""
    box, grid = _form(window, f"Change {words.called(now)}" if now else "New station", button)
    now = now or NEW
    fields = {}
    for n, (name, label) in enumerate((
            ("host", "The _address of the station's server"), ("port", "P_ort"),
            ("mount", "Mount _point, for AzuraCast usually only a slash"), ("user", "_User name, usually source"),
            ("password", "Pass_word"),
            ("label", "Name in your _list, only you see it"),
            ("name", "The _name that listeners see, such as on a status page"))):
        if name == "port":
            field = Gtk.SpinButton.new_with_range(1, 65535, 1)
            field.set_value(now["port"])
            field.set_activates_default(True)
        else:
            field = Gtk.Entry(text=password if name == "password" else now.get(name, ""), activates_default=True)
        fields[name] = field
        _row(grid, n + (name in ("label", "name")), label, field)
    fields["password"].set_visibility(False)
    fields["password"].set_input_purpose(Gtk.InputPurpose.PASSWORD)
    # Each time it is asked for anew, so that it is not seen by accident.
    shown = Gtk.CheckButton(label="S_how the password", use_underline=True)
    shown.connect("toggled", lambda *_a: fields["password"].set_visibility(shown.get_active()))
    kind = Gtk.ComboBoxText()
    for key_, label in FORMATS:
        kind.append(key_, label)
    kind.set_active_id(now["format"])
    grid.attach(shown, 1, 5, 1, 1)
    _row(grid, 8, "_Format", kind)
    rate = Gtk.ComboBoxText()
    for r in sorted({*BITRATES, now["bitrate"]}):
        rate.append(str(r), f"{r} kilobits a second")
    rate.set_active_id(str(now["bitrate"]))
    _row(grid, 9, "_Quality", rate)
    secure = Gtk.CheckButton(label="_Encrypted connection (https)", use_underline=True, active=now["https"])
    grid.attach(secure, 0, 10, 2, 1)
    box.show_all()
    fields["host"].grab_focus()
    got = None
    while box.run() == Gtk.ResponseType.OK:
        fields["port"].update()
        host, port, mount, https = address(fields["host"].get_text(), int(fields["port"].get_value()),
                                           fields["mount"].get_text().strip(), secure.get_active())
        password = fields["password"].get_text()
        wrong = None
        if not host or any(c.isspace() or c == "/" for c in host):
            wrong = "host", "The address is missing, or it is not an address."
        elif any(c.isspace() for c in mount):
            wrong = "mount", "There is a space in the mount point."
        elif not password:
            wrong = "password", "The password is missing."
        if wrong:
            tell(box, wrong[1], "Your station can tell you what belongs there.", Gtk.MessageType.WARNING)
            fields[wrong[0]].grab_focus()
            continue
        got = ({"host": host, "port": port, "mount": mount, "https": https, "user": fields["user"].get_text(),
                "label": fields["label"].get_text(), "name": fields["name"].get_text(), "format": kind.get_active_id(),
                "bitrate": int(rate.get_active_id())}, password)
        break
    box.destroy()
    return got


class Lines(Gtk.Dialog):
    """A list of things that are used or not, and what can be done with them:
    Enter changes one, Space uses it or not, Delete removes it, Control+N adds
    one. do has what does it, by the names of the buttons."""

    kind = List

    def __init__(self, window, title, name, add, empty, do):
        super().__init__(title=title, transient_for=window, modal=True, default_width=640, default_height=360)
        self.owner, self.empty, self.do = window, empty, do
        self.things = []
        self.list = self.kind(name)
        self.list.connect("row-activated", lambda *_a: self.with_one("change"))
        self.list.connect("key-press-event", self.on_list_key)
        self.connect("key-press-event", self.on_key)
        self.list.connect("cursor-changed", lambda *_a: self.name_buttons())
        inside = self.get_content_area()
        inside.set_spacing(8)
        self.about = Gtk.Label(xalign=0, wrap=True)
        inside.pack_start(self.about, False, False, 0)
        inside.pack_start(scrolled(self.list), True, True, 0)
        row = Gtk.Box(spacing=6)
        self.buttons = {}
        for button, label in (("add", add), ("change", "C_hange"), ("use", self.use_words(None)), ("remove", "_Remove")):
            if not label:
                continue
            self.buttons[button] = Gtk.Button(label=label, use_underline=True)
            self.buttons[button].connect("clicked", lambda _b, button=button: (
                self.do["add"]() if button == "add" else self.with_one(button)))
            row.pack_start(self.buttons[button], False, False, 0)
        inside.pack_start(row, False, False, 0)
        self.add_button("_Close", Gtk.ResponseType.CLOSE)
        self.show_all()

    def use_words(self, thing):
        raise NotImplementedError

    def show_things(self, things, lines, about):
        self.things = things
        self.list.fill(lines)
        self.about.set_text(about if things else self.empty)
        self.name_buttons()

    def one(self):
        return next((s for s in self.things if s["id"] == self.list.current()), None)

    def with_one(self, what):
        s = self.one()
        if s:
            self.do[what](s)
        else:
            self.owner.say(self.empty)

    def name_buttons(self):
        s = self.one()
        for name in ("change", "use", "remove"):
            if name in self.buttons:
                self.buttons[name].set_sensitive(bool(s))
        if "use" in self.buttons:
            self.buttons["use"].set_label(self.use_words(s))

    def on_key(self, _dialog, event):
        """Control+N works on the buttons too: an empty list has no line to be on."""
        held = event.state & Gtk.accelerator_get_default_mod_mask()
        if Gdk.keyval_name(event.keyval) not in ("n", "N") or held != Gdk.ModifierType.CONTROL_MASK:
            return False
        self.do["add"]()
        return True

    def on_list_key(self, _list, event):
        key = Gdk.keyval_name(event.keyval)
        if event.state & Gtk.accelerator_get_default_mod_mask():
            return False
        elif key in ("space", "KP_Space"):
            self.with_one("use")
        elif key in ("Delete", "KP_Delete"):
            self.with_one("remove")
        else:
            return False
        return True

    def show_new(self, number):
        """Goes to a line that was just added."""
        self.list.go(number)
        self.list.grab_focus()

    def start(self):
        (self.list if self.things else self.buttons["add"]).grab_focus()
        self.run()
        self.destroy()


class Stations(Lines):
    """The list of stations. A check box says whether one gets the show."""

    kind = Checks

    def __init__(self, window):
        super().__init__(window, "Your stations", "Stations", "_Add a station",
                         "There is no station yet. Control+N adds one.",
                         {"add": window.station_add, "change": window.station_change, "use": window.station_use,
                          "remove": window.station_remove})
        # When the box has shown its new state: a question can follow.
        self.list.connect("checked", lambda _l, number, _on: GLib.idle_add(
            lambda: [window.station_use(s) for s in self.things if s["id"] == number] and False))
        self.go_on = Gtk.Button(label="_Broadcast to the selected stations", use_underline=True)
        self.go_on.connect("clicked", lambda _b: window.station_broadcast())
        group = Gtk.AccelGroup()        # the key of the main window, here too
        self.add_accel_group(group)
        self.go_on.add_accelerator("clicked", group, Gdk.KEY_g, Gdk.ModifierType.CONTROL_MASK | Gdk.ModifierType.SHIFT_MASK,
                                   Gtk.AccelFlags.VISIBLE)
        self.get_content_area().pack_start(self.go_on, False, False, 0)
        self.go_on.show()

    def use_words(self, _s):
        return ""       # The check boxes do that.

    def fill(self, stations, stream):
        states = {one["id"]: one["state"] for one in stream.get("stations") or []}
        self.show_things(stations, [(s["id"], words.station(s, states.get(s["id"])), s["use"]) for s in stations],
                         "Space checks a station, and Enter changes it. The button sends your show to all that are checked, "
                         "and so does Control+B in the main window.")
        self.go_on.set_sensitive(bool(stations))


class Schedule(Lines):
    """The list of what plays by itself, and when."""

    def __init__(self, window):
        super().__init__(window, "Your schedule", "Schedule", "_Add an entry",
                         "The schedule is empty. Control+N adds something that plays by itself, and Control+Shift+N a "
                         "rotation that fills every hour.",
                         {"add": window.entry_add, "change": window.entry_change, "use": window.entry_use,
                          "remove": window.entry_remove})
        self.list.set_size_request(-1, 160)
        row = Gtk.Box(spacing=6)
        rotation = Gtk.Button(label="Add a r_otation for every hour", use_underline=True)
        rotation.connect("clicked", lambda _b: window.rotation_add())
        made = Gtk.Button(label="Open the folder of _playlists", use_underline=True)
        made.connect("clicked", lambda _b: window.open_playlists())
        self.on = Gtk.CheckButton(label="The schedule is switched o_n", use_underline=True)
        self.on.connect("toggled", self.switched)
        for w in (rotation, made, self.on):
            row.pack_start(w, False, False, 0)
        self.with_computer = Gtk.CheckButton(label="S_tart with the computer, and go on with the schedule if it is switched on",
                                             use_underline=True, active=autostart.is_on())
        self.with_computer.connect("toggled", lambda check: window.start_with_computer(check.get_active()))
        stations = window.settings["stations"]
        self.station = _choice([("0", "No station"), ("-1", "Every station that is checked in your list")][:2 if stations else 1] +
                               [(str(st["id"]), words.called(st)) for st in stations], str(window.settings["schedule_station"] if stations else 0))
        hint = ("The schedule connects to it when it starts with the computer, and when you switch the schedule on." if stations
                else "There is no station yet. Control+Shift+B in the main window adds one.")
        self.station.get_accessible().set_description(hint)
        self.station.set_tooltip_text(hint)
        self.station.connect("changed", lambda box: window.schedule_station(int(box.get_active_id())))
        air = Gtk.Grid(column_spacing=12)
        _row(air, 0, "_Go on the air by itself at", self.station)
        for w in (row, self.with_computer, air):
            self.get_content_area().pack_start(w, False, False, 0)
            w.show_all()

    def switched(self, check):
        if check.get_active() == bool(self.owner.settings.get("schedule_off")):
            self.owner.act_schedule_use()

    def on_key(self, dialog, event):
        held = event.state & Gtk.accelerator_get_default_mod_mask()
        both = Gdk.ModifierType.CONTROL_MASK | Gdk.ModifierType.SHIFT_MASK
        name = Gdk.keyval_name(event.keyval)
        if held == both and name in ("n", "N", "d", "D"):
            self.owner.rotation_add() if name in "nN" else self.owner.act_schedule_use()
            return True
        return super().on_key(dialog, event)

    def use_words(self, e):
        return "S_witch it off" if e and e["on"] else "S_witch it on"

    def fill(self, schedule):
        off = bool(self.owner.settings.get("schedule_off"))
        self.on.set_active(not off)
        self.show_things(schedule, [(e["id"], words.entry(e)) for e in schedule], "The whole schedule is switched off. "
                         "Control+Shift+D switches it on." if off else (words.next_entry(schedule) or "Everything is switched off.") + " The schedule goes on when this "
                         "program is closed." + ("" if autostart.is_on() else " After the computer was restarted, open it once."))


def _source(path):
    """A song, folder or playlist in the list of an entry."""
    kind = "folder" if os.path.isdir(path) else "playlist" if path.lower().endswith(
        tuple("." + p for p in PLAYLISTS)) else "cue sheet" if path.lower().endswith(".cue") else "song"
    name = os.path.basename(path) if kind == "folder" else os.path.splitext(os.path.basename(path))[0]
    return f"{'' if os.path.exists(path) else 'Missing: '}{name}, {kind} in {os.path.basename(os.path.dirname(path)) or '/'}"


REPEATS = [("every", "Every day", range(7)), ("work", "Monday to Friday", range(5)),
           ("weekend", "Saturday and Sunday", (5, 6))] + [
    (str(n), f"Every week on {day}", (n,)) for n, day in enumerate(words.DAYS)]
TAKES = [("all", "Everything"), ("one", "One playlist, folder or song of the list, the next one each time"),
         ("songs", "Some songs, going on where it stopped the last time"),
         ("hours", "A new playlist for each hour, one song from each of the list in turn")]
EVERY = [(1, "hour")] + [(n, f"{n} hours") for n in (2, 3, 4, 6, 8, 12, 24)]
YEAR = [("all", "The whole year"), ("months", "Only in the months that are checked below"),
        ("dates", "Only from one date to another, every year")]
STARTS = [("after", "When the song that is playing ends"), ("now", "At once, and what is playing fades out"),
          ("end", "At the end of the running order")]
NEW_ENTRY = {"name": "", "minute": 360, "days": list(range(7)), "paths": [], "take": "all", "count": 10, "mix": False,
             "start": "after", "until": 0, "every": 1, "months": [], "from": "", "to": ""}
ROTATION = dict(NEW_ENTRY, minute=0, take="hours", mix=True)


def _choice(some, now):
    box = Gtk.ComboBoxText()
    for name, label in some:
        box.append(name, label)
    box.set_active_id(now)
    return box


def entry(window, now=None, last=None, rotation=False, look=None):
    """A new entry of the schedule, or the one in now. Gives its settings, or
    None. rotation is for a new one with a playlist for each hour. last is the folder where files were chosen before.
    look(box, paths) says how many songs are in what was added; without paths, that it is there already."""
    box, grid = _form(window, f"Change {now['name']}" if now else "New rotation for every hour" if rotation else
                      "New entry of the schedule", "_Save")
    now = dict(NEW_ENTRY, **(now or (ROTATION if rotation else {})))
    name = Gtk.Entry(text=now["name"], activates_default=True)
    _row(grid, 0, "_Name, or nothing for the name of what is played", name)
    clock = Gtk.Entry(text=words.minute(now["minute"]), activates_default=True)
    _row(grid, 1, "_Time, such as 6:30 PM", clock)
    each = now["take"] == "hours"
    all_day = Gtk.CheckButton(label="A_ll day, every hour", use_underline=True,
                              active=not each or not now["minute"] and not now["until"])
    grid.attach(all_day, 1, 2, 1, 1)
    until = Gtk.Entry(text=words.minute(now["until"]) if each else "", activates_default=True)
    _row(grid, 3, "_Until, such as 11:00 PM", until)
    known = next((i for i, _label, days in REPEATS if list(days) == now["days"]), "some")
    repeat = _choice([(i, label) for i, label, _days in REPEATS] + [("some", "The days that are checked below")], known)
    _row(grid, 4, "_Days", repeat)
    week = Gtk.Box(spacing=6)
    checks = [Gtk.CheckButton(label=day, active=n in now["days"]) for n, day in enumerate(words.DAYS)]
    for c in checks:
        week.pack_start(c, False, False, 0)
    grid.attach(week, 1, 5, 1, 1)
    year = _choice(YEAR, "dates" if now["from"] else "months" if now["months"] else "all")
    _row(grid, 6, "Time of the _year", year)
    twelve = Gtk.Grid(column_spacing=6)
    months = [Gtk.CheckButton(label=m, active=n in now["months"]) for n, m in enumerate(words.MONTHS, 1)]
    for n, c in enumerate(months):
        twelve.attach(c, n % 6, n // 6, 1, 1)
    grid.attach(twelve, 1, 7, 1, 1)
    first, final = (Gtk.Entry(text=words.date(now[name]) if now[name] else "", activates_default=True) for name in ("from", "to"))
    _row(grid, 8, "First day, such as December _1", first)
    _row(grid, 9, "Last day, such as December _26", final)
    paths = list(now["paths"])
    names = {}          # Each file is looked at once: there can be thousands, on a slow network.
    sources = List("What is played")
    frame = scrolled(sources, 70)
    frame.set_vexpand(True)
    _row(grid, 10, "What is _played", frame)
    grid.get_child_at(0, 10).set_mnemonic_widget(sources)
    row = Gtk.Box(spacing=6)
    add, folder, remove = (Gtk.Button(label=label, use_underline=True) for label in (
        "_Add songs or playlists", "Add a _folder", "_Remove from the list"))
    for b in (add, folder, remove):
        row.pack_start(b, False, False, 0)
    grid.attach(row, 1, 11, 1, 1)
    take = _choice(TAKES, now["take"])
    _row(grid, 12, "_Each time", take)
    count = Gtk.SpinButton.new_with_range(1, 500, 1)
    count.set_value(now["count"])
    count.set_activates_default(True)
    _row(grid, 13, "_How many songs each time", count)
    mix = Gtk.CheckButton(label="_Mix the songs", use_underline=True, active=now["mix"])
    grid.attach(mix, 1, 15, 1, 1)
    start = _choice(STARTS, now["start"])
    _row(grid, 16, "It _begins", start)
    often = words.every(now)
    often = _choice([(str(n), label) for n, label in EVERY + ([] if often in dict(EVERY) else [(often, f"{often} hours")])],
                    str(often))
    _row(grid, 14, "A new playlist e_very", often)

    def show(go=None):
        names.update((p, _source(p)) for p in paths if p not in names)
        sources.fill([(p, names[p]) for p in paths])
        remove.set_sensitive(bool(paths))
        if go:
            sources.go(go)
            sources.grab_focus()

    def bring(as_folder):
        got = files(box, "Add folders" if as_folder else "Add songs or playlists",
                    os.path.dirname(paths[-1]) if paths else last, folder=as_folder)
        new = [p for p in got if p not in paths]
        paths.extend(new)
        if got:
            show(got[0])
            if look:
                look(box, new)

    def take_out(*_a):
        gone = sources.current()
        if gone in paths:
            paths.remove(gone)
            show()
            (sources if paths else add).grab_focus()

    def on_sources_key(_list, event):
        if Gdk.keyval_name(event.keyval) in ("Delete", "KP_Delete"):
            take_out()
            return True
        return False

    def fit(*_a):
        """Only what counts can be reached."""
        each, part = take.get_active_id() == "hours", year.get_active_id()
        for n, there in ((1, not each or not all_day.get_active()), (2, each), (3, each and not all_day.get_active()),
                         (5, repeat.get_active_id() == "some"), (7, part == "months"), (8, part == "dates"),
                         (9, part == "dates"), (13, take.get_active_id() == "songs"), (14, each)):
            for side in (0, 1):
                w = grid.get_child_at(side, n)
                if w:
                    w.set_visible(there)
    add.connect("clicked", lambda _b: bring(False))
    folder.connect("clicked", lambda _b: bring(True))
    remove.connect("clicked", take_out)
    sources.connect("key-press-event", on_sources_key)
    for w in (repeat, take, year):
        w.connect("changed", fit)
    all_day.connect("toggled", fit)
    show()
    # Rows that are not needed are hidden before the window gets its size, or it
    # is higher than a small screen.
    box.get_content_area().show_all()
    fit()
    box.show()
    name.grab_focus()
    got = None
    while box.run() == Gtk.ResponseType.OK:
        count.update()
        typed = clock.get_text().strip()
        # What was shown counts as it is, also where times are written differently.
        minute = now["minute"] if typed == words.minute(now["minute"]) else words.minute_of(typed)
        days = next((list(d) for i, _label, d in REPEATS if i == repeat.get_active_id()),
                    [n for n, c in enumerate(checks) if c.get_active()])
        each, part, end = take.get_active_id() == "hours", year.get_active_id(), 0
        if each and all_day.get_active():
            minute = 0
        elif each:
            end = words.minute_of(until.get_text())
        some = [n for n, c in enumerate(months, 1) if c.get_active()] if part == "months" else []
        dates = [words.date_of(w.get_text()) for w in (first, final)] if part == "dates" else ["", ""]
        wrong = None
        if minute is None:
            wrong = clock, "That is not a time.", "Write it as 6:30 PM."
        elif end is None:
            wrong = until, "That is not a time.", "Write it as 11:00 PM."
        elif each and (minute % 60 or end % 60):
            wrong = (clock if minute % 60 else until), "A rotation begins and ends at a full hour.", "Write it as 6:00 PM."
        elif part == "months" and not some:
            wrong = months[0], "No month is checked.", "Check at least one month, or choose the whole year."
        elif None in dates:
            wrong = (first if dates[0] is None else final), "That is not a date.", "Write it as December 1."
        elif not days:
            wrong = checks[0], "No day is checked.", "Check at least one day, or choose every day."
        elif not paths:
            wrong = add, "There is nothing to play in it yet.", "Add songs, playlists or a folder."
        if wrong:
            tell(box, wrong[1], wrong[2], Gtk.MessageType.WARNING)
            wrong[0].grab_focus()
            continue
        got = {"name": name.get_text(), "minute": minute, "days": days, "paths": paths, "take": take.get_active_id(),
               "count": int(count.get_value()), "mix": mix.get_active(), "start": start.get_active_id(),
               "until": end, "every": int(often.get_active_id()) if each else 1, "months": some, "from": dates[0], "to": dates[1]}
        break
    box.destroy()
    return got


def show_help(window):
    """The help, as a text to read with the arrow keys."""
    box = Gtk.Dialog(title="Help for Sona Broadcast Center", transient_for=window, modal=True,
                     default_width=760, default_height=560)
    box.add_button("_Close", Gtk.ResponseType.CLOSE)
    text = Gtk.TextView(editable=False, wrap_mode=Gtk.WrapMode.WORD, left_margin=8, right_margin=8,
                        accepts_tab=False)
    text.get_accessible().set_name("Help")
    text.get_buffer().set_text(keys.help_text())
    text.get_buffer().place_cursor(text.get_buffer().get_start_iter())
    scroll = Gtk.ScrolledWindow(vexpand=True)
    scroll.add(text)
    box.get_content_area().pack_start(scroll, True, True, 0)
    box.show_all()
    text.grab_focus()
    box.run()
    box.destroy()


def jingle_lines(jingles, playing):
    return {n: words.jingle(n, jingles.get(n), n in playing) for n in range(1, 25)}
