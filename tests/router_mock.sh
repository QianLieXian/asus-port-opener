#!/bin/sh
set -eu
REPO=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
BOX=$(mktemp -d)
trap 'rm -rf "$BOX"' EXIT
mkdir -p "$BOX/bin" "$BOX/jffs/scripts" "$BOX/tmp"
export STATE="$BOX"
export PATH="$BOX/bin:$PATH"
sed "s|/jffs|$BOX/jffs|g;s|/tmp/.asus-port-opener-lock|$BOX/tmp/lock|g;s|/proc/self/status|$BOX/tmp/status|g;s|^SYS_PATH=.*|SYS_PATH=$BOX/bin:/usr/bin:/bin|" "$REPO/router.sh" > "$BOX/router.sh"
cat > "$BOX/bin/id" <<'SH'
#!/bin/sh
echo "${MOCK_UID-0}"
SH
# Simulate BusyBox firmware with no mktemp executable. The router script,
# unlike this test runner, must never try to invoke it.
cat > "$BOX/bin/mktemp" <<'SH'
#!/bin/sh
echo called > "$STATE/unexpected-mktemp"
echo 'sh: mktemp: not found' >&2
exit 127
SH
cat > "$BOX/bin/mkdir" <<'SH'
#!/bin/sh
case "$1" in
    */.asus-port-opener.*) [ "${MOCK_MKDIR-1}" = 1 ] || exit 1;;
esac
exec /bin/mkdir "$@"
SH
cat > "$BOX/bin/iptables" <<'SH'
#!/bin/sh
set -eu
op=$1
shift
if [ "$op" = -S ]; then
    [ "${MOCK_IPT_READ-1}" = 1 ] || exit 4
    if [ "$#" -eq 0 ]; then
        cat "$STATE/snapshot"
        while read -r row; do
            proto=tcp; port=$row
            case "$port" in
                manual:*) manual=true; port=${port#manual:};;
                *) manual=false;;
            esac
            case "$port" in *:*) proto=${port%%:*}; port=${port#*:};; esac
            if "$manual"; then comment=''; else comment=' -m comment --comment "ASUS-Port-Opener-managed"'; fi
            printf '%s\n' "-A INPUT -p $proto -m $proto --dport $port$comment -j ACCEPT"
        done < "$STATE/rules"
    else [ "$*" = INPUT ]
    fi
    exit
fi
[ "$1" = INPUT ] || exit 2
shift
if [ "$op" = -I ]; then [ "$1" = 1 ] || exit 2; shift; fi
[ "$1" = -p ] && [ "$3" = --dport ] || exit 2
proto=$2; port=$4
[ "$proto" = tcp ] || [ "$proto" = udp ] || exit 2
shift 4
managed=false
if [ "${1-}" = -m ]; then
    [ "$1 $2 $3 $4" = "-m comment --comment ASUS-Port-Opener-managed" ] || exit 2
    managed=true
    shift 4
fi
[ "$*" = '-j ACCEPT' ] || exit 2
if "$managed"; then
    case "$proto" in tcp) key=$port;; *) key=$proto:$port;; esac
else
    key=manual:$proto:$port
fi
case "$op" in
 -C) [ "${MOCK_IPT_CHECK-1}" = 1 ] || exit 2; grep -Fqx "$key" "$STATE/rules";;
 -I) "$managed" && [ "${MOCK_IPT_OPEN-1}" = 1 ] || exit 2
     printf '%s\n' "$key" >> "$STATE/rules";;
 -D) "$managed" && [ "${MOCK_IPT_DELETE-1}" = 1 ] || exit 2
     grep -Fqx "$key" "$STATE/rules" || exit 1
     awk -v k="$key" '$0==k && !removed++ {next} {print}' "$STATE/rules" > "$STATE/rules.next"
     mv "$STATE/rules.next" "$STATE/rules";;
 *) exit 2;;
esac
SH
cat > "$BOX/bin/nvram" <<'SH'
#!/bin/sh
set -eu
case "$1" in
 get) cat "$STATE/nvram";;
 set) printf '%s\n' "${2#*=}" > "$STATE/nvram";;
 commit) [ "${MOCK_COMMIT-1}" = 1 ];;
 *) exit 2;;
esac
SH
chmod +x "$BOX/bin/"*
: > "$BOX/rules"
echo 0 > "$BOX/nvram"
F="$BOX/jffs/scripts/firewall-start"
run() { PATH=/usr/bin:/bin sh "$BOX/router.sh" "$@"; }
line() { printf '%s\n' "$1" | grep -Fqx "$2"; }
reject() { if "$@" >"$BOX/rejected" 2>&1; then echo 'Expected failure' >&2; exit 1; fi; }
sh -n "$REPO/router.sh"
line "$(run probe)" CONNECTED=1
line "$(run probe)" "IPTABLES=$BOX/bin/iptables"
line "$(run query 28000)" LIVE=0
line "$(run open 28000 temporary)" LIVE=1
[ ! -e "$F" ] && [ "$(cat "$BOX/nvram")" = 0 ]
line "$(run open 28000 temporary)" PERSISTENT=0
[ "$(wc -l < "$BOX/rules")" -eq 1 ]
printf '#!/bin/sh\n# marker before update\nprintf "ORIGINAL\\n"\nexit 0' > "$F"
before=$(cat "$F")
r=$(run open 28000 persistent)
line "$r" PERSISTENT=1
line "$r" LIVE=1
[ "$(cat "$BOX/nvram")" = 1 ]
backup=$(printf '%s\n' "$r" | sed -n 's/^BACKUP=//p')
[ "$(cat "$backup")" = "$before" ]
[ "$(tail -n +3 "$F")" = "$(printf '%s\n' "$before" | tail -n +2)" ] || exit 1
[ -x "$F" ]
cp "$F" "$BOX/current"
run open 28000 persistent >/dev/null
cmp "$F" "$BOX/current"
[ "$(wc -l < "$BOX/rules")" -eq 1 ]
: > "$BOX/rules"
line "$(run query 28000)" LIVE=0
line "$(run query 28000)" PERSISTENT=1
[ "$(sh "$F")" = ORIGINAL ]
line "$(run query 28000)" LIVE=1
echo 0 > "$BOX/nvram"
line "$(run query 28000)" PERSISTENT=disabled
reject env MOCK_COMMIT=0 sh "$BOX/router.sh" open 65535 persistent
cmp "$F" "$BOX/current"
[ "$(cat "$BOX/nvram")" = 0 ]
reject env MOCK_IPT_OPEN=0 sh "$BOX/router.sh" open 44444 persistent
cmp "$F" "$BOX/current"
[ "$(cat "$BOX/nvram")" = 0 ]
line "$(run query 44444)" LIVE=0
reject env MOCK_IPT_CHECK=0 sh "$BOX/router.sh" query 28000
reject env MOCK_UID=1000 sh "$BOX/router.sh" query 28000
grep -Fq 'effective UID 1000' "$BOX/rejected"
# Minimal remote PATH: no id executable, but the kernel reports the true euid.
sed "s|^SYS_PATH=.*|SYS_PATH=$BOX/bin|" "$BOX/router.sh" > "$BOX/min.sh"
mv "$BOX/bin/id" "$BOX/bin/id.disabled"
minimal() { PATH='' /bin/sh "$BOX/min.sh" "$@"; }
printf 'Name:\tsh\nUid:\t1000\t0\t0\t0\n' > "$BOX/tmp/status"
line "$(minimal probe)" CONNECTED=1
printf 'Uid:\t0\t1000\t0\t0\n' > "$BOX/tmp/status"
reject minimal open 32112 temporary
grep -Fq 'effective UID 1000' "$BOX/rejected"
! grep -Fqx 32112 "$BOX/rules"
printf 'Uid:\t0\n' > "$BOX/tmp/status"
reject minimal probe
grep -Fq 'Cannot determine the SSH effective UID' "$BOX/rejected"
cat > "$BOX/bin/busybox" <<'SH'
#!/bin/sh
[ "$*" = 'id -u' ] || exit 1
echo 0
SH
chmod +x "$BOX/bin/busybox"
line "$(minimal probe)" CONNECTED=1
rm -f "$BOX/tmp/status" "$BOX/bin/busybox"
mv "$BOX/bin/id.disabled" "$BOX/bin/id"
for p in '' 0 028000 65536 9876543210100 -1 '22; id' '1 2'; do
  reject run open "$p" persistent
done
cmp "$F" "$BOX/current"
mv "$F" "$F.real"
ln -s "$F.real" "$F"
reject run open 28001 persistent
[ -L "$F" ]
rm "$F"
line "$(run open 65535 persistent)" PERSISTENT=1
sh -n "$F"
line "$(run query 65535)" LIVE=1
# A v1.0.0-managed rule is recognized and upgraded without making duplicates.
printf '#!/bin/sh\n%s\n# keep me\n' 'iptables -C INPUT -p tcp --dport 30000 -j ACCEPT 2>/dev/null || iptables -I INPUT 1 -p tcp --dport 30000 -j ACCEPT # ASUS-Port-Opener TCP 30000' > "$F"
line "$(run query 30000)" PERSISTENT=1
line "$(run open 30000 persistent)" PERSISTENT=1
[ "$(grep -c 'ASUS-Port-Opener tcp 30000' "$F")" = 1 ]
grep -Fq '# keep me' "$F"
# Full query is one read, independent of target port, and must never mutate.
echo '-P INPUT DROP' > "$BOX/snapshot"
cp "$BOX/rules" "$BOX/before-list"
: > "$BOX/rules"
r=$(run query-all)
line "$r" QUERY_ALL=1
line "$r" '匹配规则: 0 条'
line "$r" QUERY_ALL_END=1
cp "$BOX/before-list" "$BOX/rules"
cat >> "$BOX/snapshot" <<'RULES'
-P FORWARD DROP
-N LAN_ONLY
-N NESTED
-N UNREACHABLE
-A INPUT -p tcp -i br0 --dport 1025 -j ACCEPT
-A INPUT -p tcp ! --dport 7777 -j ACCEPT
-A INPUT -p tcp --dport 7778 -j DROP
-A INPUT -p tcp -m comment --comment "escaped \" fake --dport 7779 -j ACCEPT" -j RETURN
-A INPUT -p udp -i br0 -j LAN_ONLY
-A LAN_ONLY -g NESTED
-A NESTED -p udp -m multiport --dports 53,1000:1002 -j ACCEPT
-A UNREACHABLE -p udp --dport 7780 -j ACCEPT
-A FORWARD -p tcp --dport 7781 -j ACCEPT
RULES
r=$(run query-all)
line "$r" 'TCP 1025  [INPUT]'
line "$r" 'UDP 53,1000-1002  [NESTED]'
line "$r" 'TCP 65535  [INPUT]'
line "$r" QUERY_ALL_END=1
! printf '%s\n' "$r" | grep -Eq '777[789]|778[01]'
cmp "$BOX/rules" "$BOX/before-list"
reject env MOCK_IPT_READ=0 sh "$BOX/router.sh" query-all
! grep -q QUERY_ALL_END "$BOX/rejected"
# Close is limited to exact app-owned protocol/port and never inserts deny rules.
line "$(run open 35100 temporary tcp)" PROTOCOL=tcp
line "$(run open 35100 persistent udp)" PROTOCOL=udp
line "$(run open 35100 persistent udp)" PERSISTENT=1
line "$(run open 35101 persistent udp)" PERSISTENT=1
printf 'manual:udp:35100\nmanual:tcp:7777\n1025\n22\n' >> "$BOX/rules"
before_hook=$(cat "$F")
r=$(SSH_CONNECTION='192.0.2.2 54321 192.0.2.1 1025' run close udp:35100 tcp:7777 tcp:1025 tcp:22)
line "$r" CLOSED=udp:35100
line "$r" 'UNAVAILABLE=tcp:7777 not-app-managed'
line "$r" 'UNAVAILABLE=tcp:1025 ssh-protected'
line "$r" 'UNAVAILABLE=tcp:22 ssh-protected'
line "$r" CLOSE_DONE=1
line "$r" QUERY_ALL_END=1
[ "$(grep -Fxc 'manual:udp:35100' "$BOX/rules")" = 1 ]
[ "$(grep -Fxc '35100' "$BOX/rules")" = 1 ]
if grep -Eq '^(udp:35100)$' "$BOX/rules" || grep -Fq 'ASUS-Port-Opener udp 35100' "$F"; then exit 1; fi
grep -Fq 'ASUS-Port-Opener udp 35101' "$F"
grep -Fqx '1025' "$BOX/rules"
grep -Fqx '22' "$BOX/rules"
backup=$(printf '%s\n' "$r" | sed -n 's/^BACKUP=//p')
[ "$(cat "$backup")" = "$before_hook" ]
r=$(run close tcp:35100)
line "$r" 'UNAVAILABLE=tcp:35100 ssh-protected'
grep -Fqx 35100 "$BOX/rules"
before_hook=$(cat "$F")
r=$(MOCK_IPT_DELETE=0 run close udp:35101)
line "$r" 'UNAVAILABLE=udp:35101 delete-failed'
[ "$(cat "$F")" = "$before_hook" ]
grep -Fqx udp:35101 "$BOX/rules"
r=$(SSH_CONNECTION='192.0.2.2 54321 192.0.2.1 1025' run close tcp:35100 udp:35101)
line "$r" CLOSED=tcp:35100
line "$r" CLOSED=udp:35101
line "$r" CLOSE_DONE=1
r=$(MOCK_IPT_CHECK=0 run close udp:35100)
line "$r" 'UNAVAILABLE=udp:35100 cannot-confirm-removal'
line "$r" QUERY_ALL_END=1
# A pasted oversized selection is rejected in its entirety, before any writes.
set --
i=30000
while [ "$i" -lt 30129 ]; do set -- "$@" "udp:$i"; i=$((i+1)); done
cp "$BOX/rules" "$BOX/before-overflow"
reject run close "$@"
grep -Fq 'Choose 1 to 128' "$BOX/rejected"
cmp "$BOX/before-overflow" "$BOX/rules"
reject run close udp:35100 udp:35100
reject run close udp:35100 'udp:1; echo x'
reject run open 35100 temporary udp
grep -Fq 'untagged rule' "$BOX/rejected"

before_hook=$(cat "$F")
reject env MOCK_MKDIR=0 sh "$BOX/router.sh" open 47984 persistent tcp
grep -Fq 'Cannot create a private staging directory' "$BOX/rejected"
[ "$(cat "$F")" = "$before_hook" ]
if grep -Fqx 47984 "$BOX/rules" || [ -e "$BOX/unexpected-mktemp" ]; then exit 1; fi
# A firmware utility named sh can print errors and still return success.
# Start the script with the real interpreter, then poison the router PATH.
cat > "$BOX/bin/sh" <<'SH'
#!/bin/sh
printf '%s\n' 'Error: Invalid switch' >&2
echo invoked > "$STATE/unexpected-sh"
exit 0
SH
chmod +x "$BOX/bin/sh"
printf '#!/bin/sh\n%s\n' 'iptables -C INPUT -p tcp --dport 28000 -j ACCEPT 2>/dev/null || iptables -I INPUT 1 -p tcp --dport 28000 -j ACCEPT # AudioShare-28000' > "$F"
before_audio=$(tail -n +2 "$F")
r=$(run open 47984 persistent tcp)
line "$r" LIVE=1
line "$r" PERSISTENT=1
grep -Fqx "$before_audio" "$F"
if [ -e "$BOX/unexpected-sh" ]; then exit 1; fi
run open 47984 persistent tcp >/dev/null
grep -Fqx "$before_audio" "$F"
r=$(SSH_CONNECTION='192.0.2.2 54321 192.0.2.1 1025' run close tcp:47984)
line "$r" CLOSED=tcp:47984
grep -Fqx "$before_audio" "$F"
if [ -e "$BOX/unexpected-sh" ]; then exit 1; fi
# Invalid syntax must fail before replacing the user's hook or allowing traffic.
printf '#!/bin/sh\nif then\n' > "$F"
cp "$F" "$BOX/broken-original"
reject run open 47984 persistent tcp
grep -Fq 'syntax check failed' "$BOX/rejected"
cmp "$F" "$BOX/broken-original"
if grep -Fqx 47984 "$BOX/rules"; then exit 1; fi
rm -f "$BOX/bin/sh"
mv "$BOX/bin/iptables" "$BOX/bin/iptables.disabled"
reject run open 32111 temporary
grep -Fq 'No firewall change was made' "$BOX/rejected"
! grep -Fqx 32111 "$BOX/rules"
printf '%s\n' 'Router mock tests passed: connection probe, input validation, live/persistent query, idempotence, script preservation, backup, reboot hook, rollback, protocol-aware close, SSH and unmanaged-rule protection, and persistent edits without mktemp, shadowed sh, and invalid startup scripts.'
