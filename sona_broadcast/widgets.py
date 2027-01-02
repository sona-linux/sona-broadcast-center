"""The parts the window is made of: lists that keep their place while the show
changes them, and rows of buttons that are one stop for Tab.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import gi

gi.require_version("Gtk", "3.0")
from gi.repository import Atk, Gdk, GObject, Gtk, Pango  # noqa: E402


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


class Checks(Gtk.Box):
    """A list of check boxes, each with a number that stays its own. It is one
    stop for Tab: Up, Down, Home and End go from one to the next, Space checks
    one, and Enter activates it. It is used as a List is."""

    __gsignals__ = {"row-activated": (GObject.SignalFlags.RUN_FIRST, None, ()),
                    "cursor-changed": (GObject.SignalFlags.RUN_FIRST, None, ()),
                    "checked": (GObject.SignalFlags.RUN_FIRST, None, (object, bool))}

    def __init__(self, title):
        super().__init__(orientation=Gtk.Orientation.VERTICAL, spacing=4, margin=6)
        self.get_accessible().set_name(title)
        self.get_accessible().set_role(Atk.Role.PANEL)
        self.boxes, self.place, self.filling = {}, None, False

    def ids(self):
        return list(self.boxes)

    def current(self):
        return self.place

    def go(self, number):
        """The keyboard comes to this one. It goes there at once when it is in the list."""
        if number not in self.boxes:
            return False
        inside = any(b.has_focus() for b in self.boxes.values())
        self.place = number
        for n, b in self.boxes.items():
            b.set_can_focus(n == number or b.has_focus())
        if inside:
            self.boxes[number].grab_focus()
        for n, b in self.boxes.items():
            b.set_can_focus(n == number)
        self.emit("cursor-changed")
        return True

    def grab_focus(self):
        if self.place in self.boxes:
            self.boxes[self.place].grab_focus()

    def fill(self, lines):
        """Shows [(number, text, whether it is checked)]. Only what has changed
        is touched, as in a List."""
        was, now = self.ids(), [n for n, _text, _on in lines]
        self.filling = True
        for number, text, on in lines:
            b = self.boxes.get(number)
            if b is None:
                b = self.boxes[number] = Gtk.CheckButton(label=text, active=on)
                b.connect("toggled", self.on_toggled, number)
                b.connect("key-press-event", self.on_key, number)
                b.connect("focus-in-event", self.on_focus, number)
                self.pack_start(b, False, False, 0)
                b.show()
            if b.get_label() != text:
                b.set_label(text)
            if b.get_active() != on:
                b.set_active(on)
        if self.place not in now:
            at = was.index(self.place) if self.place in was else 0
            self.place = None
            if now:
                self.go(now[min(at, len(now) - 1)])
        for number in was:
            if number not in now:
                self.boxes.pop(number).destroy()
        self.filling = False

    def on_toggled(self, box, number):
        if not self.filling:
            self.emit("checked", number, box.get_active())

    def on_focus(self, _box, _event, number):
        if number != self.place:    # by the mouse
            self.go(number)
        return False

    def on_key(self, _box, event, number):
        key, ids = Gdk.keyval_name(event.keyval), self.ids()
        if event.state & Gtk.accelerator_get_default_mod_mask():
            return False
        at = ids.index(number)
        to = {"Up": at - 1, "KP_Up": at - 1, "Down": at + 1, "KP_Down": at + 1, "Home": 0, "End": len(ids) - 1}.get(key)
        if to is not None:
            self.go(ids[min(max(to, 0), len(ids) - 1)])
        elif key in ("Return", "KP_Enter", "ISO_Enter"):
            self.emit("row-activated")
        else:
            return False
        return True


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
