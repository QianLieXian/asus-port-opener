#!/bin/sh
# Shared POSIX payload; delivered over SSH stdin, never fetched by the router.
set -u
export LC_ALL=C
# An SSH exec shell need not inherit the interactive login PATH.
SYS_PATH=/sbin:/usr/sbin:/bin:/usr/bin:/usr/local/sbin:/usr/local/bin
PATH="$SYS_PATH${PATH:+:$PATH}"
export PATH
find_exe() {
    name=$1
    rest=$PATH
    while :; do
        dir=${rest%%:*}
        case "$dir" in /*)
            if [ -f "$dir/$name" ] && [ -x "$dir/$name" ]; then
                printf '%s\n' "$dir/$name"
                return 0
            fi
        ;; esac
        [ "$rest" != "$dir" ] || return 1
        rest=${rest#*:}
    done
}
die() { printf '%s\n' "$*" >&2; exit 1; }

print_uid() {
    case "$1" in ''|*[!0-9]*) return 1;; esac
    printf '%s\n' "$1"
}
effective_uid() {
    # /proc reports real, effective, saved and filesystem UIDs, in that order.
    # BusyBox builds can omit the id applet or its symlink.
    if [ -r /proc/self/status ]; then
        while read -r field real effective remainder; do
            case "$field" in
                Uid:) print_uid "$effective" && return 0; break;;
            esac
        done < /proc/self/status
    fi
    if id_exe=$(find_exe id) && uid_text=$("$id_exe" -u 2>/dev/null); then
        print_uid "$uid_text" && return 0
    fi
    if busybox_exe=$(find_exe busybox) && uid_text=$("$busybox_exe" id -u 2>/dev/null); then
        print_uid "$uid_text" && return 0
    fi
    return 1
}

ACTION=${1-}
SCRIPTS=/jffs/scripts
FILE=$SCRIPTS/firewall-start
LOCK=/tmp/.asus-port-opener-lock
TMP=''
BACKUP=''
PERSIST_CHANGED=0
HAD_FILE=0
cleanup() {
    [ -z "$TMP" ] || rm -f "$TMP"
    rmdir "$LOCK" 2>/dev/null || :
}
lock() {
    mkdir "$LOCK" 2>/dev/null || die 'Another port operation is in progress (or a stale lock exists).'
    trap cleanup 0
    trap 'exit 1' HUP INT TERM
}
IPT=$(find_exe iptables) || die 'Cannot find IPv4 iptables in system directories or SSH PATH. No firewall change was made. Check the firmware or paste the read-only diagnostic from the README.'
NVRAM=$(find_exe nvram) || NVRAM=''
euid=$(effective_uid) || die 'Cannot determine the SSH effective UID: /proc/self/status and id are unavailable. No firewall change was made.'
[ "$euid" = 0 ] || die "SSH session is not root (effective UID $euid). No firewall change was made."
if [ "$ACTION" = query-all ]; then
    rules=$("$IPT" -S) || die 'Could not read IPv4 firewall rules.'
    # Walk chains reachable from INPUT only. Rules are displayed as configured,
    # not evaluated for any particular interface, source or packet.
    rows=$(printf '%s\n' "$rules" | awk '
        $1 == "-P" && $2 == "INPUT" { policy = $3 }
        $1 == "-N" { declared[$2] = 1 }
        $1 == "-A" {
            line = $0
            gsub(/"([^"\\]|\\.)*"/, "__quoted__", line)
            n = split(line, field, /[[:space:]]+/)
            num++
            chain[num] = field[2]
            raw[num] = $0
            for (i = 3; i < n; i++) {
                f = field[i]
                if (f == "-j" || f == "--jump" || f == "-g" || f == "--goto") target[num] = field[++i]
                else if (f == "-p" || f == "--protocol") {
                    if (field[i-1] != "!") proto[num] = field[i+1]
                    i++
                } else if (f ~ /^--(dport|dports|destination-port|destination-ports)$/) {
                    if (field[i-1] != "!" && field[i+1] != "!" && field[i+1] ~ /^[0-9]+([,:][0-9]+)*$/) ports[num] = field[i+1]
                    else ports[num] = ""
                    i++
                } else if (f ~ /^(--comment|--log-prefix|--string|--hex-string)$/) i++
            }
        }
        END {
            if (policy == "") exit 2
            print "INPUT 默认策略: " policy
            reachable["INPUT"] = 1
            do {
                changed = 0
                for (i = 1; i <= num; i++)
                    if (reachable[chain[i]] && declared[target[i]] && !reachable[target[i]]) {
                        reachable[target[i]] = 1
                        changed = 1
                    }
            } while (changed)
            count = 0
            for (i = 1; i <= num; i++)
                if (reachable[chain[i]] && target[i] == "ACCEPT" && ports[i] != "" && proto[i] ~ /^(tcp|udp)$/) {
                    label = toupper(proto[i]) " " ports[i]
                    gsub(/:/, "-", label)
                    print label "  [" chain[i] "]"
                    print "  " raw[i]
                    count++
                }
            if (!count) print "未发现明确指定目标端口的 TCP/UDP 放行规则。"
            print "匹配规则: " count " 条"
        }') || die 'Could not interpret the IPv4 firewall rule list.'
    printf 'QUERY_ALL=1\n%s\nQUERY_ALL_END=1\n' "$rows"
    exit 0
fi
"$IPT" -S INPUT >/dev/null || die 'Found iptables, but could not read IPv4 INPUT; check firmware and SSH privileges.'
if [ "$ACTION" = probe ]; then
    printf 'CONNECTED=1\nIPTABLES=%s\n' "$IPT"
    exit 0
fi
PORT=${2-}
case "$ACTION" in open|query) :;; *) die 'Unknown operation.';; esac
case "$PORT" in ''|0*|*[!0-9]*) die 'Invalid TCP port.';; esac
[ "${#PORT}" -le 5 ] && [ "$PORT" -le 65535 ] || die 'TCP port must be 1-65535.'
MARK="# ASUS-Port-Opener TCP $PORT"
LEGACY="iptables -C INPUT -p tcp --dport $PORT -j ACCEPT 2>/dev/null || iptables -I INPUT 1 -p tcp --dport $PORT -j ACCEPT $MARK"
boot_dir=${IPT%/*}
case "$boot_dir" in
    *[!a-zA-Z0-9_./-]*) boot_dir='' ;;
esac
BOOT_PATH="${boot_dir:+$boot_dir:}$SYS_PATH"
BLOCK="(PATH='$BOOT_PATH'; export PATH; iptables -C INPUT -p tcp --dport $PORT -j ACCEPT 2>/dev/null || iptables -I INPUT 1 -p tcp --dport $PORT -j ACCEPT) $MARK"
has_block() {
    grep -Fqx "$LEGACY" "$FILE" || grep -Fqx "$BLOCK" "$FILE" ||
        grep -F "$MARK" "$FILE" | grep -F "iptables -I INPUT 1 -p tcp --dport $PORT -j ACCEPT) $MARK" >/dev/null
}
has_rule() { "$IPT" -C INPUT -p tcp --dport "$PORT" -j ACCEPT 2>/dev/null; }
read_live() {
    has_rule
    rc=$?
    case "$rc" in 0) printf 1;; 1) printf 0;; *) die 'Could not check the live iptables rule.';; esac
}
persist_state() {
    if [ -r "$FILE" ] && has_block; then
        if [ -x "$FILE" ] && [ -n "$NVRAM" ] && [ "$("$NVRAM" get jffs2_scripts 2>/dev/null)" = 1 ]; then
            printf 1
        else
            printf disabled
        fi
    else
        printf 0
    fi
}
report() {
    live=$(read_live) || exit 1
    printf 'PORT=%s\nLIVE=%s\nPERSISTENT=%s\n' "$PORT" "$live" "$(persist_state)"
}
if [ "$ACTION" = query ]; then report; exit 0; fi
MODE=${3-}
case "$MODE" in temporary|persistent) :;; *) die 'Unknown persistence mode.';; esac
lock
restore_file() {
    if [ "$PERSIST_CHANGED" = 1 ]; then
        if [ "$HAD_FILE" = 1 ]; then
            mv -f "$BACKUP" "$FILE" || printf '%s\n' 'Rollback failed; use the firewall-start backup in /jffs/scripts.' >&2
        else
            rm -f "$FILE" || printf '%s\n' 'Rollback failed; inspect firewall-start in /jffs/scripts.' >&2
        fi
    fi
}
if [ "$MODE" = persistent ]; then
    [ -n "$NVRAM" ] || die 'Persistent mode requires ASUS firmware with JFFS user-script support.'
    [ -d /jffs ] && [ -w /jffs ] || die 'JFFS is not writable; enable and initialize it first.'
    [ ! -L "$SCRIPTS" ] || die 'JFFS script directory is a symlink; no changes made.'
    mkdir -p "$SCRIPTS" || die 'Cannot create JFFS script directory.'
    [ ! -L "$FILE" ] || die 'firewall-start is a symlink; no changes made.'
    if [ -e "$FILE" ]; then
        [ -f "$FILE" ] && [ -r "$FILE" ] || die 'Existing firewall-start is not a readable regular file.'
        HAD_FILE=1
        if [ -s "$FILE" ]; then
            IFS= read -r first < "$FILE" || first=${first-}
            case "$first" in '#!'*/sh|'#!'*/ash|'#!'*/bash|'#!'*/busybox\ sh|'#!'*/env\ sh|'#!'*/env\ bash) :;; *) die 'Existing firewall-start has no supported shell shebang; no changes made.';; esac
        fi
    fi
    if [ ! -s "$FILE" ] || ! grep -Fqx "$BLOCK" "$FILE" || [ ! -x "$FILE" ]; then
        if [ "$HAD_FILE" = 1 ]; then
            BACKUP=$(mktemp "$SCRIPTS/firewall-start.apo-backup.XXXXXX") || die 'Cannot prepare backup.'
            cp -p "$FILE" "$BACKUP" || die 'Cannot back up existing firewall-start.'
        fi
        TMP=$(mktemp "$SCRIPTS/.firewall-start.apo.XXXXXX") || die 'Cannot prepare firewall-start update.'
        if [ "$HAD_FILE" = 1 ]; then cp -p "$FILE" "$TMP" || die 'Cannot preserve firewall-start permissions.'; fi
        if [ ! -s "$FILE" ]; then
            printf '#!/bin/sh\n%s\n' "$BLOCK" > "$TMP" || die 'Cannot write firewall-start.'
        elif ! grep -Fqx "$BLOCK" "$FILE"; then
            # Replace precisely this tool's older rule for the same port, never unrelated shell lines.
            { printf '%s\n%s\n' "$first" "$BLOCK" &&
                tail -n +2 "$FILE" | awk -v old="$LEGACY" -v tail="iptables -I INPUT 1 -p tcp --dport $PORT -j ACCEPT) $MARK" '$0 != old && !(index($0,"(PATH=")==1 && substr($0,length($0)-length(tail)+1)==tail)'; } > "$TMP" ||
                die 'Cannot write firewall-start.'
        fi
        chmod u+x "$TMP" && sh -n "$TMP" || die 'firewall-start did not pass syntax verification.'
        mv -f "$TMP" "$FILE" || die 'Cannot install updated firewall-start.'
        TMP=''
        PERSIST_CHANGED=1
    fi
    old_setting=$("$NVRAM" get jffs2_scripts 2>/dev/null)
    if [ "$old_setting" != 1 ]; then
        if ! ("$NVRAM" set jffs2_scripts=1 && "$NVRAM" commit); then
            restore_file
            "$NVRAM" set "jffs2_scripts=$old_setting" >/dev/null 2>&1 || :
            die 'Could not enable JFFS user scripts; firewall-start update was rolled back where possible.'
        fi
    fi
fi
restore_setting() {
    if [ "$MODE" = persistent ] && [ "${old_setting-1}" != 1 ]; then
        ("$NVRAM" set "jffs2_scripts=$old_setting" && "$NVRAM" commit) >/dev/null 2>&1 || :
    fi
}
live=$(read_live) || { restore_file; restore_setting; exit 1; }
if [ "$live" = 0 ]; then
    if ! "$IPT" -I INPUT 1 -p tcp --dport "$PORT" -j ACCEPT; then
        restore_file
        if [ "$MODE" = persistent ] && [ "${old_setting-1}" != 1 ]; then
            ("$NVRAM" set "jffs2_scripts=$old_setting" && "$NVRAM" commit) >/dev/null 2>&1 || :
        fi
        die 'Could not open the port; inspect the router error above.'
    fi
fi
report
if [ -n "$BACKUP" ] && [ -f "$BACKUP" ]; then printf 'BACKUP=%s\n' "$BACKUP"; fi
