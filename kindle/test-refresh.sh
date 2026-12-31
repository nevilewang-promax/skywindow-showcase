#!/bin/sh
# Offline regression for the real daemon. No network, powerd or display access.
set -eu
PATH="/usr/bin:/bin:$PATH"
export PATH
BASE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -f "$tmp/conf" "$tmp/lipc-get-prop" "$tmp/headers.txt" "$tmp/next.png" "$tmp/current.png" "$tmp/skywindow.log" "$tmp/skywindow.pid" "$tmp/requests" "$tmp/renders" "$tmp/old"; rmdir "$tmp"' EXIT
export SKYWINDOW_RUN_DIR="$tmp" SKYWINDOW_CONF="$tmp/conf"
PATH="$tmp:$PATH"
cat > "$tmp/lipc-get-prop" <<'LIPC'
#!/bin/sh
case "$2" in battLevel) echo 87 ;; isCharging) echo 1 ;; esac
LIPC
chmod +x "$tmp/lipc-get-prop"
cat > "$tmp/conf" <<'CONF'
SERVER_URL=http://offline.invalid/display.png?token=redacted
POLL_INTERVAL=5
RETRY_INTERVAL=1
PREVENT_SCREENSAVER=0
KEEP_WIFI_ALIVE=0
OFFLINE_NOTICE_AFTER=1
sleep() { :; }
curl() {
 echo "$*" >> "$RUN_DIR/requests"
 n=$(wc -l < "$RUN_DIR/requests")
 case $n in
  1) tag=a ;;
  2) echo 304; return ;;
  3) tag=b ;;
  4) cp "$CUR_PNG" "$RUN_DIR/old"; tag=b ;;
  5) tag=b; echo 'X-SkyWindow-Command: refresh 42' > "$HDR_FILE" ;;
  6|7) tag=c; echo 'X-SkyWindow-Command: reconnect 43' > "$HDR_FILE" ;;
  8) return 1 ;;
  9) tag=d ;;
  *) tag=bad ;;
 esac
 echo "ETag: \"$tag\"" >> "$HDR_FILE"
 printf '\211PNG\r\n\032\n%s' "$tag" > "$TMP_PNG"
 echo 200
}
fbink() {
 case "$*" in *-g*) ;; *) return 0 ;; esac
 n=$(wc -l < "$RUN_DIR/requests")
 echo "$n $*" >> "$RUN_DIR/renders"
 case "$n" in
  3) return 1 ;;
  9) RUNNING=0 ;;
  *) if [ "$n" -gt 9 ]; then exit 2; fi ;;
 esac
 return 0
}
CONF
/bin/sh "$BASE/skywindow.sh"
grep -q 'X-SkyWindow-Device: v1 87 1' "$tmp/requests"
sed -n '2p;3p' "$tmp/requests" | grep -q 'If-None-Match: "a"'
if sed -n '4p;7p;9p' "$tmp/requests" | grep -q 'If-None-Match'; then exit 1; fi
sed -n '6p' "$tmp/requests" | grep -q ' 5 42 '
sed -n '8p' "$tmp/requests" | grep -q ' 5 43 '
test "$(tail -c 1 "$tmp/old")" = a
test "$(tail -c 1 "$tmp/current.png")" = d
test "$(awk '{print $1}' "$tmp/renders" | xargs)" = '1 3 4 5 7 9'
test "$(grep -c 'GC16' "$tmp/renders")" = 5
grep -q 'Showing offline notice' "$tmp/skywindow.log"
if grep -q 'redacted' "$tmp/skywindow.log"; then exit 1; fi
echo 'PASS: heartbeat, 304, failed partial, cache preservation, full retry, command ACKs, network recovery'

cat >> "$tmp/conf" <<'CONF'
curl() {
 printf '\211PNG\r\n\032\ne' > "$TMP_PNG"
 echo 200
}
fbink() { return 1; }
CONF
if /bin/sh "$BASE/skywindow.sh" --once; then exit 1; fi
test "$(tail -c 1 "$tmp/current.png")" = d
cat >> "$tmp/conf" <<'CONF'
curl() { echo invalid > "$TMP_PNG"; echo 200; }
fbink() { return 0; }
CONF
if /bin/sh "$BASE/skywindow.sh" --once; then exit 1; fi
test "$(tail -c 1 "$tmp/current.png")" = d
echo 'PASS: one-shot render errors and invalid PNG rejected'
