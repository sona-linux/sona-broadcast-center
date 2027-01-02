#!/usr/bin/env bash
# Tests the window with a display, a sound system and a file manager of its
# own; nothing of it is seen or heard.
#   tests/window-test.sh PROGRAM [PART...]     (PROGRAM: result/bin/sona-broadcast)
set -uo pipefail
cd "$(dirname "$0")/.." || exit
program=$(realpath "$1") && shift
[ $# -gt 0 ] || set -- show paste jingles crash station breaks record place schedule rotation scan folders mute computer
logs=$(mktemp -d /tmp/sbc-logs-XXXXXX) && trap 'rm -rf "$logs"' EXIT
declare -A runs
for part in "$@"; do
    timeout 150 tests/private.sh python3 tests/window_test.py "$program" "$part" > "$logs/$part" 2>&1 &
    runs[$part]=$!
done
failed=0
for part in "$@"; do
    wait "${runs[$part]}" || failed=1
    echo "== $part" && cat "$logs/$part"
done
exit $failed
