#!/bin/sh
# SkyWindow refresh daemon for an FBInk-enabled Kindle.
# Requires a compatible, modified reader.
# BusyBox ash compatible. Runtime files live in RAM.

set -u

BASE_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
CONF_FILE="${SKYWINDOW_CONF:-$BASE_DIR/skywindow.conf}"
RUN_DIR="${SKYWINDOW_RUN_DIR:-/var/tmp/skywindow}"
PID_FILE="$RUN_DIR/skywindow.pid"
LOG_FILE="$RUN_DIR/skywindow.log"
HDR_FILE="$RUN_DIR/headers.txt"
TMP_PNG="$RUN_DIR/next.png"
CUR_PNG="$RUN_DIR/current.png"
GUI_STATE_FILE="$RUN_DIR/stopped_gui"
DISABLE_AUTOSTART_FILE="$BASE_DIR/DISABLE_AUTOSTART"

# Defaults may be overridden in skywindow.conf.
SERVER_URL=""
POLL_INTERVAL=5
RETRY_INTERVAL=5
MAX_RETRY_INTERVAL=60
CONNECT_TIMEOUT=4
HTTP_TIMEOUT=8
FULL_REFRESH_EVERY=15
FULL_REFRESH_INTERVAL_SEC=1800
PARTIAL_WAVEFORM="GL16"
FULL_WAVEFORM="GC16"
SCALE_MODE="fit"
RENDER_W=""
RENDER_H=""
PREVENT_SCREENSAVER=1
KEEP_WIFI_ALIVE=1
STOP_FRAMEWORK=0
FRONTLIGHT=-1
OFFLINE_NOTICE_AFTER=6
AUTOSTART_DELAY=25
FBINK_BIN=""
LOG_MAX_LINES=400

BOOT_MODE=0
ONCE_MODE=0
for arg in "$@"; do
	case "$arg" in
		--boot) BOOT_MODE=1 ;;
		--once) ONCE_MODE=1 ;;
	esac
done

mkdir -p "$RUN_DIR"

log() {
	ts=$(date '+%Y-%m-%d %H:%M:%S' 2>/dev/null || echo "unknown")
	printf '%s %s\n' "$ts" "$*" >> "$LOG_FILE"
}

trim_log() {
	if [ -f "$LOG_FILE" ]; then
		lines=$(wc -l < "$LOG_FILE" 2>/dev/null || echo 0)
		if [ "$lines" -gt "$LOG_MAX_LINES" ] 2>/dev/null; then
			tail -n "$((LOG_MAX_LINES / 2))" "$LOG_FILE" > "$LOG_FILE.tmp" 2>/dev/null && mv "$LOG_FILE.tmp" "$LOG_FILE"
		fi
	fi
}

if [ "$BOOT_MODE" -eq 1 ] && [ -f "$DISABLE_AUTOSTART_FILE" ]; then
	log "DISABLE_AUTOSTART present; skipping boot start"
	exit 0
fi

if [ ! -f "$CONF_FILE" ]; then
	log "Config not found: $CONF_FILE (copy skywindow.conf.example to skywindow.conf)"
	exit 1
fi

# shellcheck disable=SC1090
. "$CONF_FILE"

if [ -z "$SERVER_URL" ]; then
	log "SERVER_URL is empty in $CONF_FILE"
	exit 1
fi

find_fbink() {
	if [ -n "$FBINK_BIN" ] && [ -x "$FBINK_BIN" ]; then
		echo "$FBINK_BIN"
		return 0
	fi
	if command -v fbink >/dev/null 2>&1; then
		command -v fbink
		return 0
	fi
	for candidate in \
		/mnt/us/libkh/bin/fbink \
		/mnt/us/usbnet/bin/fbink \
		/mnt/us/extensions/MRInstaller/bin/PW2/fbink \
		/mnt/us/extensions/MRInstaller/bin/K5/fbink \
		/mnt/us/koreader/fbink \
		/usr/local/bin/fbink \
		/usr/bin/fbink
	do
		if [ -x "$candidate" ]; then
			echo "$candidate"
			return 0
		fi
	done
	return 1
}

FBINK=$(find_fbink) || {
	log "fbink binary not found; install FBInk (MRPI/KUAL) or set FBINK_BIN in $CONF_FILE"
	exit 1
}

HTTP_CLIENT=""
if command -v curl >/dev/null 2>&1; then
	HTTP_CLIENT="curl"
elif command -v wget >/dev/null 2>&1; then
	HTTP_CLIENT="wget"
else
	log "Neither curl nor wget is available"
	exit 1
fi

# Only the persistent client holds the PID lock.
if [ "$ONCE_MODE" -eq 0 ]; then
	if [ -f "$PID_FILE" ]; then
		old_pid=$(cat "$PID_FILE" 2>/dev/null || echo "")
		if [ -n "$old_pid" ] && kill -0 "$old_pid" 2>/dev/null; then
			log "Already running with PID $old_pid; exiting"
			exit 0
		fi
	fi
	echo "$$" > "$PID_FILE"
fi

RUNNING=1
FORCE_FULL=1
LAST_ETAG=""
SLEEP_PID=""

on_stop() {
	RUNNING=0
	if [ -n "$SLEEP_PID" ]; then
		kill "$SLEEP_PID" 2>/dev/null || true
	fi
}

on_force_refresh() {
	FORCE_FULL=1
	LAST_ETAG=""
	if [ -n "$SLEEP_PID" ]; then
		kill "$SLEEP_PID" 2>/dev/null || true
	fi
}

interruptible_sleep() {
	sec="$1"
	if [ "$sec" -le 0 ] 2>/dev/null; then
		return
	fi
	sleep "$sec" &
	SLEEP_PID=$!
	wait "$SLEEP_PID" 2>/dev/null || true
	SLEEP_PID=""
}

apply_power_keepalive() {
	if [ "$PREVENT_SCREENSAVER" -eq 1 ] && command -v lipc-set-prop >/dev/null 2>&1; then
		lipc-set-prop com.lab126.powerd preventScreenSaver 1 >/dev/null 2>&1 || true
	fi
	if [ "$FRONTLIGHT" -ge 0 ] 2>/dev/null && command -v lipc-set-prop >/dev/null 2>&1; then
		lipc-set-prop com.lab126.powerd flIntensity "$FRONTLIGHT" >/dev/null 2>&1 || true
	fi
}

ensure_wifi() {
	if [ "$KEEP_WIFI_ALIVE" -ne 1 ] || ! command -v lipc-get-prop >/dev/null 2>&1; then
		return
	fi
	state=$(lipc-get-prop com.lab126.wifid cmState 2>/dev/null || echo "")
	if [ "$state" != "CONNECTED" ]; then
		log "Wi-Fi state is '${state:-unknown}'; nudging wifid"
		lipc-set-prop com.lab126.cmd wirelessEnable 1 >/dev/null 2>&1 || true
		lipc-set-prop com.lab126.wifid enable 1 >/dev/null 2>&1 || true
	fi
}

stop_kindle_gui() {
	if [ "$STOP_FRAMEWORK" -ne 1 ]; then
		return
	fi
	for svc in lab126_gui framework; do
		if status "$svc" 2>/dev/null | grep -q "running"; then
			log "Stopping Kindle GUI service: $svc"
			stop "$svc" >/dev/null 2>&1 || true
			echo "$svc" > "$GUI_STATE_FILE"
			return
		fi
	done
}

restore_kindle_gui() {
	if [ -f "$GUI_STATE_FILE" ]; then
		svc=$(cat "$GUI_STATE_FILE" 2>/dev/null || echo "")
		rm -f "$GUI_STATE_FILE"
		if [ -n "$svc" ]; then
			log "Restoring Kindle GUI service: $svc"
			start "$svc" >/dev/null 2>&1 || true
		fi
	fi
}

cleanup() {
	log "Shutting down SkyWindow Kindle daemon (PID $$)"
	if [ "$PREVENT_SCREENSAVER" -eq 1 ] && command -v lipc-set-prop >/dev/null 2>&1; then
		lipc-set-prop com.lab126.powerd preventScreenSaver 0 >/dev/null 2>&1 || true
	fi
	restore_kindle_gui
	if [ "$ONCE_MODE" -eq 0 ] && [ -f "$PID_FILE" ]; then
		if [ "$(cat "$PID_FILE" 2>/dev/null)" = "$$" ]; then
			rm -f "$PID_FILE"
		fi
	fi
	rm -f "$TMP_PNG" "$HDR_FILE"
}

trap on_stop INT TERM HUP
trap on_force_refresh USR1
trap cleanup EXIT

is_valid_png() {
	f="$1"
	[ -s "$f" ] || return 1
	sig=$(dd if="$f" bs=1 skip=1 count=3 2>/dev/null)
	[ "$sig" = "PNG" ]
}

extract_etag() {
	[ -f "$HDR_FILE" ] || return 0
	tr -d '\r' < "$HDR_FILE" | awk '
		BEGIN { IGNORECASE = 1 }
		/^[Ee][Tt][Aa][Gg]:/ {
			sub(/^[^:]*:[ \t]*/, "")
			sub(/[ \t]*$/, "")
			etag = $0
		}
		END { if (etag != "") print etag }
	'
}

build_geom() {
	img="$1"
	if [ -n "$RENDER_W" ] && [ -n "$RENDER_H" ]; then
		echo "file=$img,w=$RENDER_W,h=$RENDER_H,halign=center,valign=center"
	elif [ "$SCALE_MODE" = "native" ]; then
		echo "file=$img,halign=center,valign=center"
	else
		echo "file=$img,w=-2,h=-2,halign=center,valign=center"
	fi
}

render_image() {
	img="$1"
	full="$2"
	geom=$(build_geom "$img")
	if [ "$full" -eq 1 ]; then
		"$FBINK" -q -c -f -W "$FULL_WAVEFORM" -g "$geom"
	else
		"$FBINK" -q -W "$PARTIAL_WAVEFORM" -g "$geom"
	fi
}

render_offline_notice() {
	reason="$1"
	now_str=$(date '+%H:%M:%S' 2>/dev/null || echo "--:--:--")
	"$FBINK" -q -c -f -W "$FULL_WAVEFORM" -m -y 10 "SKYWINDOW" >/dev/null 2>&1 || true
	"$FBINK" -q -m -y 13 "WAITING FOR HOST..." >/dev/null 2>&1 || true
	"$FBINK" -q -m -y 16 "$reason ($now_str)" >/dev/null 2>&1 || true
}

# Only numeric fields leave the device. Missing readings are reported as "-".
reading() {
	case "$1" in ''|*[!0-9]*) echo - ;; *) echo "$1" ;; esac
}

age_since() {
	if [ "$1" -gt 0 ] && [ "$now_ts" -ge "$1" ]; then
		echo $((now_ts - $1))
	else
		echo -
	fi
}

device_header() {
	if [ "$LAST_SENSOR_TS" -eq 0 ] || [ $((now_ts - LAST_SENSOR_TS)) -ge 60 ]; then
		LAST_SENSOR_TS=$now_ts
		BATTERY=-
		CHARGING=-
		SIGNAL=-
		if command -v lipc-get-prop >/dev/null 2>&1; then
			BATTERY=$(reading "$(lipc-get-prop com.lab126.powerd battLevel 2>/dev/null)")
			CHARGING=$(reading "$(lipc-get-prop com.lab126.powerd isCharging 2>/dev/null)")
		fi
		if [ -r /proc/net/wireless ]; then
			SIGNAL=$(awk 'NR>2 && $4+0 < 0 {print int($4); exit}' /proc/net/wireless)
		fi
	fi
	uptime_sec=-
	if [ -r /proc/uptime ]; then
		uptime_sec=$(awk '{print int($1)}' /proc/uptime)
	fi
	DEVICE_HEADER="X-SkyWindow-Device: v1 $BATTERY $CHARGING ${SIGNAL:--} ${uptime_sec:--} $(age_since "$LAST_SYNC_TS") $(age_since "$LAST_FULL_TS") $POLL_INTERVAL $ACK_ID"
}

# Accept only fixed actions and a decimal identifier. A command is acknowledged
# on the next pull after FBInk has successfully completed its full refresh.
read_command() {
	[ -f "$HDR_FILE" ] || return 0
	remote=$(awk 'tolower($1)=="x-skywindow-command:" {sub(/\r$/, ""); print $2 " " $3}' "$HDR_FILE")
	action=${remote%% *}
	id=${remote#* }
	case "$id" in ''|*[!0-9]*) return 0 ;; esac
	[ "$id" != "$ACK_ID" ] || return 0
	case "$action" in
		refresh|reconnect)
			FORCE_FULL=1
			LAST_ETAG=""
			if [ "$action" = reconnect ] && [ "$PENDING_ID" = "-" ]; then
				# Open a fresh connection with no validator. Never disable Wi-Fi.
				ensure_wifi
				RECONNECT=1
			fi
			PENDING_ID=$id
			;;
	esac
}

# Returns FETCH_STATUS (200, 304 or ERR), FETCH_ERR and FETCH_ETAG.
fetch_display() {
	device_header
	FETCH_STATUS="ERR"
	FETCH_ERR=""
	FETCH_ETAG=""
	rm -f "$TMP_PNG" "$HDR_FILE"

	if [ "$HTTP_CLIENT" = "curl" ]; then
		if [ -n "$LAST_ETAG" ]; then
			http_code=$(curl -sS -H "$DEVICE_HEADER" --connect-timeout "$CONNECT_TIMEOUT" -m "$HTTP_TIMEOUT" \
				-H "If-None-Match: $LAST_ETAG" \
				-D "$HDR_FILE" -o "$TMP_PNG" -w '%{http_code}' "$SERVER_URL" 2>/dev/null) || http_code="000"
		else
			http_code=$(curl -sS -H "$DEVICE_HEADER" --connect-timeout "$CONNECT_TIMEOUT" -m "$HTTP_TIMEOUT" \
				-D "$HDR_FILE" -o "$TMP_PNG" -w '%{http_code}' "$SERVER_URL" 2>/dev/null) || http_code="000"
		fi
		case "$http_code" in
			304)
				FETCH_STATUS="304"
				FETCH_ETAG=$(extract_etag)
				return 0
				;;
			200)
				if is_valid_png "$TMP_PNG"; then
					FETCH_STATUS="200"
					FETCH_ETAG=$(extract_etag)
					return 0
				fi
				FETCH_ERR="invalid_png"
				return 1
				;;
			000)
				FETCH_ERR="network_unreachable"
				return 1
				;;
			*)
				FETCH_ERR="http_$http_code"
				return 1
				;;
		esac
	else
		# BusyBox wget fallback compares bytes after an unconditional download.
		set -- -q -T "$HTTP_TIMEOUT" -O "$TMP_PNG"
		if [ "$WGET_HEADERS" -eq 1 ]; then
			set -- "$@" -S --header="$DEVICE_HEADER"
		fi
		if wget "$@" "$SERVER_URL" 2>"$HDR_FILE"; then
			if is_valid_png "$TMP_PNG"; then
				if [ -f "$CUR_PNG" ] && cmp -s "$TMP_PNG" "$CUR_PNG" && [ "$FORCE_FULL" -eq 0 ]; then
					FETCH_STATUS="304"
					return 0
				fi
				FETCH_STATUS="200"
				return 0
			fi
			FETCH_ERR="invalid_png"
			return 1
		fi
		FETCH_ERR="wget_failed"
		return 1
	fi
}

log "Starting SkyWindow Kindle daemon (PID $$, client=$HTTP_CLIENT, fbink=$FBINK)"

if [ "$BOOT_MODE" -eq 1 ] && [ "$AUTOSTART_DELAY" -gt 0 ] 2>/dev/null; then
	log "Boot mode: waiting ${AUTOSTART_DELAY}s for network/framework"
	interruptible_sleep "$AUTOSTART_DELAY"
	[ "$RUNNING" -eq 1 ] || exit 0
	# Allow up to 30 seconds for Wi-Fi association at boot.
	if command -v lipc-get-prop >/dev/null 2>&1; then
		w=0
		while [ "$RUNNING" -eq 1 ] && [ "$w" -lt 15 ]; do
			st=$(lipc-get-prop com.lab126.wifid cmState 2>/dev/null || echo "")
			[ "$st" = "CONNECTED" ] && break
			interruptible_sleep 2
			w=$((w + 1))
		done
	fi
fi

apply_power_keepalive
stop_kindle_gui

LAST_ETAG=""
PARTIAL_COUNT=0
LAST_SYNC_TS=0
LAST_SENSOR_TS=0
RENDER_BACKOFF=$RETRY_INTERVAL
ACK_ID=-
PENDING_ID=-
WGET_HEADERS=0
if [ "$HTTP_CLIENT" = wget ] && wget --help 2>&1 | grep -q -- '--header' && wget --help 2>&1 | grep -q -- '-S'; then
	WGET_HEADERS=1
fi
LAST_FULL_TS=0
LAST_KEEPALIVE_TS=0
FAIL_COUNT=0
OFFLINE_SHOWN=0
BACKOFF="$RETRY_INTERVAL"

while [ "$RUNNING" -eq 1 ]; do
	now_ts=$(date +%s 2>/dev/null || echo 0)

	# Renew sleep inhibition every minute after power changes.
	if [ $((now_ts - LAST_KEEPALIVE_TS)) -ge 60 ]; then
		apply_power_keepalive
		LAST_KEEPALIVE_TS="$now_ts"
		trim_log
	fi

	if fetch_display; then
		RECONNECT=0
		read_command
		if [ "$RECONNECT" -eq 1 ]; then
			log "Reconnecting without cached ETag"
			continue
		fi
		if [ "$FAIL_COUNT" -gt 0 ]; then
			log "Recovered after $FAIL_COUNT failed attempts"
		fi
		FAIL_COUNT=0
		BACKOFF="$RETRY_INTERVAL"
		need_full=$FORCE_FULL
		if [ "$OFFLINE_SHOWN" -eq 1 ]; then
			need_full=1
		elif [ "$FULL_REFRESH_EVERY" -gt 0 ] && [ "$PARTIAL_COUNT" -ge "$FULL_REFRESH_EVERY" ] && [ "$FETCH_STATUS" = 200 ]; then
			need_full=1
		elif [ "$FULL_REFRESH_INTERVAL_SEC" -gt 0 ] && [ "$PARTIAL_COUNT" -gt 0 ] && [ $((now_ts - LAST_FULL_TS)) -ge "$FULL_REFRESH_INTERVAL_SEC" ]; then
			need_full=1
		fi

		if [ "$FETCH_STATUS" = 304 ] && [ "$need_full" -eq 0 ] && [ -f "$CUR_PNG" ]; then
			LAST_SYNC_TS=$now_ts
		else
			img=$TMP_PNG
			if [ "$FETCH_STATUS" = 304 ]; then
				img=$CUR_PNG
				need_full=1
			fi
			# Preserve the previous good frame until the replacement renders.
			if [ -s "$img" ] && render_image "$img" "$need_full" && { [ "$FETCH_STATUS" = 304 ] || mv -f "$TMP_PNG" "$CUR_PNG"; }; then
				LAST_SYNC_TS=$now_ts
				if [ "$FETCH_STATUS" = 200 ]; then
					LAST_ETAG=$FETCH_ETAG
				fi
				if [ "$need_full" -eq 1 ]; then
					log "Full refresh rendered (prev_partials=$PARTIAL_COUNT)"
					PARTIAL_COUNT=0
					LAST_FULL_TS=$now_ts
					FORCE_FULL=0
					OFFLINE_SHOWN=0
					if [ "$PENDING_ID" != "-" ]; then
						ACK_ID=$PENDING_ID
						PENDING_ID=-
					fi
				else
					PARTIAL_COUNT=$((PARTIAL_COUNT + 1))
				fi
			else
				log "Render or cache update failed; retrying with full refresh"
				FORCE_FULL=1
				LAST_ETAG=""
				[ "$ONCE_MODE" -eq 1 ] && exit 1
				interruptible_sleep "$RENDER_BACKOFF"
				RENDER_BACKOFF=$((RENDER_BACKOFF * 2))
				if [ "$RENDER_BACKOFF" -gt "$MAX_RETRY_INTERVAL" ]; then
					RENDER_BACKOFF=$MAX_RETRY_INTERVAL
				fi
				continue
			fi
		fi
		RENDER_BACKOFF=$RETRY_INTERVAL
		[ "$ONCE_MODE" -eq 1 ] && break
		interruptible_sleep "$POLL_INTERVAL"
	else
		FAIL_COUNT=$((FAIL_COUNT + 1))
		log "Fetch failed (#$FAIL_COUNT): $FETCH_ERR (next retry in ${BACKOFF}s)"

		if [ "$FAIL_COUNT" -ge 3 ]; then
			ensure_wifi
		fi

		if [ "$OFFLINE_NOTICE_AFTER" -gt 0 ] && [ "$FAIL_COUNT" -ge "$OFFLINE_NOTICE_AFTER" ] && [ "$OFFLINE_SHOWN" -eq 0 ]; then
			log "Showing offline notice on screen after $FAIL_COUNT failures"
			render_offline_notice "$FETCH_ERR"
			OFFLINE_SHOWN=1
			FORCE_FULL=1
			LAST_ETAG=""
		fi

		[ "$ONCE_MODE" -eq 1 ] && exit 1
		interruptible_sleep "$BACKOFF"
		BACKOFF=$((BACKOFF * 2))
		if [ "$BACKOFF" -gt "$MAX_RETRY_INTERVAL" ]; then
			BACKOFF="$MAX_RETRY_INTERVAL"
		fi
	fi
done
