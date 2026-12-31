#!/usr/bin/env bash
# Runs a test in a world of its own (bubblewrap), so that nothing of it is ever
# heard, seen or typed on the computer it runs on:
#  - an empty /dev with no sound cards, and no network but its own loopback;
#  - folders of its own under /tmp (HOME, XDG_RUNTIME_DIR and the rest);
#  - a clean environment: the person's display, sound, D-Bus and screen reader
#    are not passed in. The test makes its own.
# The rest of the file system can only be read. When the test ends, everything
# it started ends too (--unshare-pid).
#
#   tests/private.sh PROGRAM ARGUMENTS...
# TEST_OUT=FOLDER is a folder the test may write to, for what it recorded.
set -euo pipefail
top=$(mktemp -d /tmp/sbc-test-XXXXXX)
trap 'rm -rf "$top"' EXIT
mkdir -p "$top/home" && mkdir -m 700 "$top/run"
keep=()
[ -n "${TEST_OUT:-}" ] && mkdir -p "$TEST_OUT" && keep=(--bind "$TEST_OUT" "$TEST_OUT" --setenv TEST_OUT "$TEST_OUT")
dbus=$(dirname "$(dirname "$(readlink -f "$(command -v dbus-run-session)")")")/share/dbus-1/session.conf
bwrap --ro-bind / / --dev /dev --proc /proc --tmpfs /dev/shm --tmpfs /run --bind "$top" /tmp \
    --ro-bind-try "$PWD" "$PWD" --unshare-net --unshare-ipc --unshare-pid --die-with-parent --clearenv \
    --setenv PATH "$PATH" --setenv LANG C.UTF-8 --setenv TERM dumb --setenv USER tester \
    --setenv HOME /tmp/home --setenv XDG_RUNTIME_DIR /tmp/run --setenv GIO_USE_VFS local \
    --setenv XDG_CONFIG_HOME /tmp/home/config --setenv XDG_STATE_HOME /tmp/home/state \
    --setenv XDG_DATA_HOME /tmp/home/data --setenv XDG_CACHE_HOME /tmp/home/cache \
    --setenv DBUS_SYSTEM_BUS_ADDRESS unix:path=/tmp/run/no-system-bus "${keep[@]}" --chdir "$PWD" \
    dbus-run-session --config-file="$dbus" -- "$@"
