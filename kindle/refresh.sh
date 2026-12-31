#!/bin/sh
# Ask the running client for a full refresh.

set -u

BASE_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
PID_FILE="/var/tmp/skywindow/skywindow.pid"

if [ -f "$PID_FILE" ]; then
	pid=$(cat "$PID_FILE" 2>/dev/null || echo "")
	if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
		kill -USR1 "$pid" 2>/dev/null && echo "Sent full-refresh signal (USR1) to PID $pid" && exit 0
	fi
fi

echo "Daemon not running; performing single-shot fetch & full refresh"
exec /bin/sh "$BASE_DIR/skywindow.sh" --once
