"""Starting with the computer: a file in the folder autostart, which the desktop
reads when the person is logged in. The file itself is the setting.

Copyright (C) 2026 Chase and the Sona team. GPL-3.0-or-later.
"""

import os

COMMAND, NAME = "sona-broadcast", "Sona Broadcast Center"
OPTION = "--with-computer"
# It waits a little, so that the screen reader, the sound and the drives are
# there first. TryExec: when the program is removed, the file does nothing.
TEXT = f"""[Desktop Entry]
Type=Application
Name={NAME}
Comment=Goes on with the schedule when the computer is started
Exec={COMMAND} {OPTION}
TryExec={COMMAND}
Icon={COMMAND}
Terminal=false
X-MATE-Autostart-Delay=10
X-GNOME-Autostart-Delay=10
"""


def path():
    there = os.environ.get("XDG_CONFIG_HOME", "")
    return os.path.join(there if os.path.isabs(there) else os.path.expanduser("~/.config"), "autostart", COMMAND + ".desktop")


def is_on():
    return os.path.exists(path())


def switch(on):
    """Raises OSError when it can't be done."""
    if on:
        os.makedirs(os.path.dirname(path()), exist_ok=True)
        with open(path(), "w", encoding="utf-8") as f:
            f.write(TEXT)
    elif is_on():
        os.unlink(path())
