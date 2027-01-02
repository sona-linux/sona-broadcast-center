"""Copying and pasting: songs between this window and the file manager, both
ways, and from place to place in the running order.

What is copied here is offered in the ways file managers know (a list of
addresses, and the lists of Caja, Nautilus and Nemo), as text, and in a way of
our own, which also says which lines were cut. What is cut is never offered as
files: a file manager would move somebody's music.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import json
import os

import gi

gi.require_version("Gtk", "3.0")
from gi.repository import Gdk, GLib, Gtk  # noqa: E402

OURS = "application/x-sona-broadcast"
# Caja has a name of its own for the list that Nautilus and Nemo use.
MANAGERS = ("x-special/gnome-copied-files", "x-special/mate-copied-files")
ADDRESSES = "text/uri-list"
TEXTS = ("UTF8_STRING", "text/plain;charset=utf-8", "text/plain")


def address(path):
    return GLib.filename_to_uri(path, None)


def paths_of(addresses):
    """The files that some addresses name; what is not a file here is left out."""
    found = []
    for one in addresses:
        one = one.strip().strip("\0")
        if one.startswith("file:"):
            try:
                found.append(GLib.filename_from_uri(one)[0])
            except GLib.Error:
                continue
    return found


def paths_in_text(text):
    """Files whose paths were copied as text, one on each line, also in quotes.
    It is all or nothing: other text is not a list of songs."""
    lines = [line.strip().strip("\"'") for line in text.replace("\r", "").split("\n") if line.strip()]
    found = [paths_of([line])[0] if paths_of([line]) else os.path.expanduser(line) for line in lines]
    return found if found and all(os.path.isabs(p) and os.path.exists(p) for p in found) else []


class Clipboard:
    """The computer's clipboard, for one window."""

    def __init__(self, widget):
        # GTK's own way to offer something in several forms can't be used from
        # Python, so the window owns the selection itself.
        self.widget = widget
        self.offers = {}
        self.wanted = []
        widget.connect("selection-get", self.give)
        widget.connect("selection-clear-event", self.lost)

    def put(self, paths, lines=(), cut=False, session=""):
        """Offers songs. lines are their numbers in the running order."""
        offers = {OURS: json.dumps({"paths": paths, "lines": list(lines), "cut": cut, "session": session}).encode()}
        files = [p for p in paths if os.path.isabs(p)]     # A talk break is no file.
        if not cut:
            addresses = [address(p) for p in files]
            offers[ADDRESSES] = "".join(a + "\r\n" for a in addresses).encode()
            for kind in MANAGERS:
                offers[kind] = "\n".join(["copy"] + addresses).encode()
        for kind in TEXTS:
            offers[kind] = "\n".join(files).encode()
        self.wanted = list(offers)
        Gtk.selection_clear_targets(self.widget, Gdk.SELECTION_CLIPBOARD)
        for n, kind in enumerate(self.wanted):
            Gtk.selection_add_target(self.widget, Gdk.SELECTION_CLIPBOARD, Gdk.Atom.intern(kind, False), n)
        self.offers = offers
        return Gtk.selection_owner_set(self.widget, Gdk.SELECTION_CLIPBOARD, Gtk.get_current_event_time())

    def give(self, _widget, data, info, _time):
        if info < len(self.wanted) and self.wanted[info] in self.offers:
            kind = self.wanted[info]
            data.set(Gdk.Atom.intern(kind, False), 8, self.offers[kind])

    def lost(self, _widget, event):
        if event.selection == Gdk.SELECTION_CLIPBOARD:
            self.offers = {}
        return False

    def clear(self):
        """After a cut was pasted, so that it is not pasted twice."""
        if self.offers:
            self.offers = {}
            Gtk.selection_owner_set(None, Gdk.SELECTION_CLIPBOARD, Gtk.get_current_event_time())

    def take(self):
        """What can be pasted: (what we put there ourselves or None, the files)."""
        board = Gtk.Clipboard.get(Gdk.SELECTION_CLIPBOARD)

        def look(kind):
            got = board.wait_for_contents(Gdk.Atom.intern(kind, False))
            return bytes(got.get_data()) if got is not None and got.get_length() > 0 else b""
        ours = look(OURS)
        if ours:
            ours = json.loads(ours)
            return ours, ours["paths"]
        for kind in MANAGERS:
            # The first line says "copy" or "cut". Here both only read the files.
            found = paths_of(look(kind).decode("utf-8", "replace").split("\n")[1:])
            if found:
                return None, found
        found = paths_of(a for a in look(ADDRESSES).decode("utf-8", "replace").splitlines() if not a.startswith("#"))
        return None, found or paths_in_text(board.wait_for_text() or "")
