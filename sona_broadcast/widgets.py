"""The parts the window is made of: lists that keep their place while the show
changes them, and rows of buttons that are one stop for Tab.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import gi

gi.require_version("Gtk", "3.0")
from gi.repository import Gtk, Pango  # noqa: E402


class List(Gtk.TreeView):
    """Lines of text, each with a number that stays its own."""

    def __init__(self, title, several=False):
        self.store = Gtk.ListStore(object, str)
        super().__init__(model=self.store, headers_visible=False, enable_search=False)
        text = Gtk.CellRendererText(ellipsize=Pango.EllipsizeMode.END)
        self.append_column(Gtk.TreeViewColumn(title, text, text=1))
        self.get_accessible().set_name(title)
        self.several = several
        self.get_selection().set_mode(Gtk.SelectionMode.MULTIPLE if several else Gtk.SelectionMode.BROWSE)

    def ids(self):
        return [row[0] for row in self.store]

    def current(self):
        """The number of the line the keyboard is on, or None."""
        path, _column = self.get_cursor()
        return self.store[path][0] if path is not None and path.get_indices()[0] < len(self.store) else None

    def selected(self):
        """The numbers of the selected lines from top to bottom, or of the line
        the keyboard is on."""
        _model, paths = self.get_selection().get_selected_rows()
        now = self.current()
        return [self.store[p][0] for p in paths] or ([now] if now is not None else [])

    def go(self, number, select=()):
        """Puts the keyboard on a line, with other lines selected as well."""
        ids = self.ids()
        if number not in ids:
            return False
        if self.current() != number or self.selected() != [number]:
            self.set_cursor(Gtk.TreePath.new_from_indices([ids.index(number)]), None, False)
        if self.several and select:
            chosen = set(select)
            for i, one in enumerate(ids):
                if one in chosen:
                    self.get_selection().select_path(Gtk.TreePath.new_from_indices([i]))
        return True

    def fill(self, lines):
        """Shows [(number, text)]. Only what has changed is touched: the screen
        reader reads again what is touched, and the keyboard stays where it is."""
        was, now = self.ids(), [n for n, _text in lines]
        if was != now:
            place, chosen = self.current(), self.selected()
            at = was.index(place) if place in was else 0
            same = 0
            while same < min(len(was), len(now)) and was[same] == now[same]:
                same += 1
            end = 0
            while end < min(len(was), len(now)) - same and was[-1 - end] == now[-1 - end]:
                end += 1
            for _ in range(len(was) - end - same):
                self.store.remove(self.store.get_iter(Gtk.TreePath.new_from_indices([same])))
            for i in range(same, len(now) - end):
                self.store.insert(i, [now[i], lines[i][1]])
            if now:
                there = set(now)
                # The line that was there; or else the one that took its place.
                self.go(place if place in there else now[min(at, len(now) - 1)], [n for n in chosen if n in there])
        for row, (_number, text) in zip(self.store, lines):
            if row[1] != text:
                row[1] = text


class Buttons(Gtk.Box):
    """A row of buttons. Tab goes to the row, Left and Right go from button to
    button, so that the lists are only a few Tabs apart."""

    def __init__(self, title):
        super().__init__(spacing=4)
        self.get_accessible().set_name(title)
        self.all = []

    def add_button(self, button):
        button.set_can_focus(not self.all)
        self.all.append(button)
        self.pack_start(button, False, False, 0)

    def only(self, some):
        """Shows only some of the buttons, and the row only when it has any."""
        for b in self.all:
            b.set_visible(b in some)
        there = [b for b in self.all if b in some]
        self.set_visible(bool(there))
        if there and not any(b.get_can_focus() for b in there):
            for b in self.all:
                b.set_can_focus(b is there[0])

    def step(self, button, by):
        """Left and Right. True when the row is where the keyboard is."""
        if button not in self.all:
            return False
        there = [b for b in self.all if b.get_visible()]
        to = there[(there.index(button) + by) % len(there)]
        to.set_can_focus(True)
        to.grab_focus()
        if to is not button:
            button.set_can_focus(False)
        return True


def scrolled(widget, height=-1):
    box = Gtk.ScrolledWindow(hscrollbar_policy=Gtk.PolicyType.NEVER, shadow_type=Gtk.ShadowType.IN,
                             min_content_height=height)
    box.add(widget)
    return box
