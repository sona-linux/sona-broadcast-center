#!/usr/bin/env bash
# Tests the engine with a sound system of its own; nothing of it is heard.
#   tests/sound-test.sh ENGINE [PART...]
set -uo pipefail
cd "$(dirname "$0")/.." || exit
engine=$(realpath "$1") && shift
[ $# -gt 0 ] || set -- show busy devices no-microphone restart station record
logs=$(mktemp -d /tmp/sbc-logs-XXXXXX) && trap 'rm -rf "$logs"' EXIT
declare -A runs
for part in "$@"; do
    timeout 120 tests/private.sh python3 tests/sound_test.py "$engine" "$part" > "$logs/$part" 2>&1 &
    runs[$part]=$!
done
failed=0
for part in "$@"; do
    wait "${runs[$part]}" || failed=1
    echo "== $part" && cat "$logs/$part"
done
exit $failed
