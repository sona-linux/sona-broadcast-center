"""What the screen reader is given to say.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import os
import subprocess

import gi

gi.require_version("Atk", "1.0")
from gi.repository import Atk, GObject  # noqa: E402

CAN_ANNOUNCE = "announcement" in GObject.signal_list_names(Atk.Object)


def log(kind, words):
    """For the tests: what was said, and where the keyboard went."""
    path = os.environ.get("SONA_SAY_LOG")
    if path:
        with open(path, "a", encoding="utf-8") as f:
            f.write(f"{kind}|{words}\n")


def say(window, words):
    """Said by the screen reader, in its own voice."""
    if not words:
        return
    log("SAY", words)
    if CAN_ANNOUNCE:
        window.get_accessible().emit("announcement", words)
    else:       # an ATK from before 2023
        try:
            subprocess.Popen(["spd-say", "--", words], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                             stderr=subprocess.DEVNULL)
        except OSError:
            pass
