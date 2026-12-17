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
WORKDIR=''
BACKUP=''
PERSIST_CHANGED=0
HAD_FILE=0
TAG=ASUS-Port-Opener-managed
ACTIVE_LOCK=0
cleanup() {
    [ -z "$TMP" ] || rm -f "$TMP"
    [ -z "$WORKDIR" ] || rmdir "$WORKDIR" 2>/dev/null || :
    if [ "$ACTIVE_LOCK" = 1 ]; then rmdir "$LOCK" 2>/dev/null || :; fi
}
lock() {
    mkdir "$LOCK" 2>/dev/null || die 'Another port operation is in progress (or a stale lock exists).'
    ACTIVE_LOCK=1
    trap cleanup 0
    trap 'exit 1' HUP INT TERM
}
# Keep backups and the staged file on JFFS, so replacing the hook is a
# same-filesystem rename. mkdir is atomic and rejects an existing name/symlink.
prepare_workdir() {
    [ -n "$WORKDIR" ] && return 0
    n=0
    while [ "$n" -lt 24 ]; do
        candidate="$SCRIPTS/.asus-port-opener.$$.$n"
        if (umask 077; mkdir "$candidate") 2>/dev/null; then
            WORKDIR=$candidate
            return 0
        fi
        [ -e "$candidate" ] || [ -L "$candidate" ] || return 1
        n=$((n+1))
    done
    return 1
}
# Some firmware exposes a hardware utility named sh earlier in PATH.
# Never execute firewall-start for validation, and never trust a validator
# that accepts invalid syntax or writes diagnostics with exit status zero.
syntax_with() {
    good=$(printf ':\n' | "$@" -n 2>&1) && [ -z "$good" ] || return 2
    if printf 'if then\n' | "$@" -n >/dev/null 2>&1; then return 2; fi
    if diagnostic=$("$@" -n "$syntax_file" 2>&1) && [ -z "$diagnostic" ]; then
        return 0
    fi
    printf '%s\n' "firewall-start syntax check failed: $diagnostic" >&2
    return 1
}
syntax_check() {
    syntax_file=$1
    validator=/bin/sh
    if [ -x "$validator" ]; then
        syntax_with "$validator"
        validation_result=$?
        [ "$validation_result" = 2 ] || return "$validation_result"
    fi
    for busy_shell in /bin/busybox /usr/bin/busybox; do
        if [ -x "$busy_shell" ]; then
            syntax_with "$busy_shell" sh
            validation_result=$?
            [ "$validation_result" = 2 ] || return "$validation_result"
        fi
    done
    printf '%s\n' 'No verified shell supports syntax-only validation; persistent changes were not applied.' >&2
    return 1
}
IPT=$(find_exe iptables) || die 'Cannot find IPv4 iptables in system directories or SSH PATH. No firewall change was made. Check the firmware or paste the read-only diagnostic from the README.'
NVRAM=$(find_exe nvram) || NVRAM=''
euid=$(effective_uid) || die 'Cannot determine the SSH effective UID: /proc/self/status and id are unavailable. No firewall change was made.'
[ "$euid" = 0 ] || die "SSH session is not root (effective UID $euid). No firewall change was made."
query_all() {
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
}
if [ "$ACTION" = query-all ]; then query_all; exit 0; fi
"$IPT" -S INPUT >/dev/null || die 'Found iptables, but could not read IPv4 INPUT; check firmware and SSH privileges.'
if [ "$ACTION" = probe ]; then
    printf 'CONNECTED=1\nIPTABLES=%s\n' "$IPT"
    exit 0
fi
valid_port() {
    case "$1" in ''|0*|*[!0-9]*) return 1;; esac
    [ "${#1}" -le 5 ] && [ "$1" -le 65535 ]
}
set_rule() {
    PORT=$1
    PROTO=$2
    MARK="# ASUS-Port-Opener $PROTO $PORT"
    SUFFIX="iptables -I INPUT 1 -p $PROTO --dport $PORT -m comment --comment $TAG -j ACCEPT) $MARK"
    LEGACY=''
    LEGACY_SUFFIX=''
    if [ "$PROTO" = tcp ]; then
        LEGACY="iptables -C INPUT -p tcp --dport $PORT -j ACCEPT 2>/dev/null || iptables -I INPUT 1 -p tcp --dport $PORT -j ACCEPT # ASUS-Port-Opener TCP $PORT"
        LEGACY_SUFFIX="iptables -I INPUT 1 -p tcp --dport $PORT -j ACCEPT) # ASUS-Port-Opener TCP $PORT"
    fi
    boot_dir=${IPT%/*}
    case "$boot_dir" in *[!a-zA-Z0-9_./-]*) boot_dir='';; esac
    BOOT_PATH="${boot_dir:+$boot_dir:}$SYS_PATH"
    BLOCK="(PATH='$BOOT_PATH'; export PATH; iptables -C INPUT -p $PROTO --dport $PORT -m comment --comment $TAG -j ACCEPT 2>/dev/null || $SUFFIX"
}
# Identify the complete generated line, never a free-form comment substring.
edit_blocks() {
    awk -v new="$BLOCK" -v tail="$SUFFIX" -v old="$LEGACY" -v legacy="$LEGACY_SUFFIX" -v mode="$1" '
        function generated(s, ending, prefix, q, body) {
            if (ending == "" || length(s) <= length(ending) || substr(s,length(s)-length(ending)+1)!=ending) return 0
            if (ending==tail) prefix="; export PATH; iptables -C INPUT -p " proto " --dport " port " -m comment --comment ASUS-Port-Opener-managed -j ACCEPT 2>/dev/null || "
            else prefix="; export PATH; iptables -C INPUT -p tcp --dport " port " -j ACCEPT 2>/dev/null || "
            s=substr(s,1,length(s)-length(ending))
            q=sprintf("%c",39)
            body=substr(s,8,length(s)-length(prefix)-8)
            return substr(s,1,7)=="(PATH=" q && substr(s,length(s)-length(prefix)+1)==prefix &&
                substr(s,length(s)-length(prefix),1)==q && body ~ /^[[:alnum:]_.:\/-]+$/
        }
        NR==1 && mode=="replace" { print; print new; next }
        $0==new || (old!="" && $0==old) || generated($0,tail) || generated($0,legacy) { hits++; next }
        mode!="check" { print }
        END { if (mode=="check" && !hits) exit 3 }
    ' proto="$PROTO" port="$PORT" "$FILE"
}
has_block() { edit_blocks check; }
iptables_rule() {
    op=$1
    case "$op" in -I) set -- -I INPUT 1;; *) set -- "$op" INPUT;; esac
    "$IPT" "$@" -p "$PROTO" --dport "$PORT" -m comment --comment "$TAG" -j ACCEPT
}
has_rule() { iptables_rule -C 2>/dev/null; }
plain_rule() { "$IPT" -C INPUT -p "$PROTO" --dport "$PORT" -j ACCEPT 2>/dev/null; }

rollback_close_file() {
    if [ -n "$CLOSE_BACKUP" ]; then
        cp -p "$CLOSE_BACKUP" "$TMP" && mv -f "$TMP" "$FILE" || die 'Could not restore startup configuration; inspect the firewall-start backup.'
    fi
}
close_one() {
    entry=$1
    set_rule "${entry#*:}" "${entry%%:*}"
    if [ "$PROTO" = tcp ] && { ! valid_port "$ssh_server_port" || [ "$PORT" = "$ssh_server_port" ] || [ "$PORT" = 22 ]; }; then
        printf 'UNAVAILABLE=%s ssh-protected\n' "$entry"; return
    fi
    has_rule
    availability=$?
    case "$availability" in
        0) :;;
        1) printf 'UNAVAILABLE=%s not-app-managed\n' "$entry"; return;;
        *) printf 'UNAVAILABLE=%s cannot-confirm-removal\n' "$entry"; return;;
    esac
    # Do not remove an active rule if a boot hook cannot be inspected safely.
    if [ -L "$SCRIPTS" ] || [ -L "$FILE" ] || { [ -e "$FILE" ] && { [ ! -f "$FILE" ] || [ ! -r "$FILE" ]; }; }; then
        printf 'UNAVAILABLE=%s boot-hook-unreadable\n' "$entry"; return
    fi
    CLOSE_BACKUP=''
    TMP=''
    if [ -f "$FILE" ]; then
        # Distinguish our no-match (3) from an awk read or execution failure.
        edit_blocks check
        hook=$?
        case "$hook" in
            0)
                prepare_workdir || die 'Cannot create a private staging directory on JFFS. No live rule was deleted.'
                CLOSE_BACKUP="$WORKDIR/firewall-start.$PROTO-$PORT.bak"
                cp -p "$FILE" "$CLOSE_BACKUP" || { rm -f "$CLOSE_BACKUP"; die 'Cannot back up existing firewall-start.'; }
                TMP="$WORKDIR/firewall-start.new"
                cp -p "$FILE" "$TMP" || die 'Cannot preserve firewall-start permissions.'
                edit_blocks remove > "$TMP" && syntax_check "$TMP" && mv -f "$TMP" "$FILE" || die 'Could not remove the startup rule; no live rule was deleted.'
                ;;
            3) :;;
            *) die 'Could not inspect the startup hook; no live rule was deleted.';;
        esac
    fi
    removed=0
    while has_rule; do
        if [ "$removed" -ge 128 ] || ! iptables_rule -D; then
            rollback_close_file
            printf 'UNAVAILABLE=%s delete-failed\n' "$entry"; return
        fi
        removed=$((removed+1))
    done
    # Read the exact match again; do not convert unexpected errors to success.
    has_rule
    rc=$?
    if [ "$rc" -ne 1 ]; then
        rollback_close_file
        printf 'UNAVAILABLE=%s cannot-confirm-removal\n' "$entry"; return
    fi
    TMP=''
    printf 'CLOSED=%s\n' "$entry"
    if [ -n "$CLOSE_BACKUP" ]; then printf 'BACKUP=%s\n' "$CLOSE_BACKUP"; fi
}
if [ "$ACTION" = close ]; then
    shift
    [ "$#" -ge 1 ] && [ "$#" -le 128 ] || die 'Choose 1 to 128 rules.'
    seen=' '
    for entry do
        case "$entry" in tcp:*|udp:*) valid_port "${entry#*:}" || die 'Invalid port in selection.';; *) die 'Invalid protocol in selection.';; esac
        case "$seen" in *" $entry "*) die 'Duplicate port in selection.';; esac
        seen="$seen$entry "
    done
    # Dropbear server address/port, not the client-side port.
    ssh_server_port=$(set -f; set -- ${SSH_CONNECTION-}; printf '%s' "${4-}")
    lock
    for entry do close_one "$entry"; done
    printf 'CLOSE_DONE=1\n'
    query_all
    exit 0
fi
case "$ACTION" in open|query) :;; *) die 'Unknown operation.';; esac
valid_port "${2-}" || die 'Port must be 1-65535.'
case "${4-tcp}" in tcp|udp) :;; *) die 'Unknown protocol.';; esac
set_rule "$2" "${4-tcp}"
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
    printf 'PORT=%s\nLIVE=%s\nPERSISTENT=%s\nPROTOCOL=%s\n' "$PORT" "$live" "$(persist_state)" "$PROTO"
}
if [ "$ACTION" = query ]; then report; exit 0; fi
MODE=${3-}
case "$MODE" in temporary|persistent) :;; *) die 'Unknown persistence mode.';; esac
lock
if ! has_rule && plain_rule; then
    die 'An untagged rule already allows this exact port. It was not adopted or duplicated; use its original settings to change it.'
fi
restore_file() {
    if [ "$PERSIST_CHANGED" = 1 ]; then
        if [ "$HAD_FILE" = 1 ]; then
            mv -f "$BACKUP" "$FILE" || printf '%s\n' 'Rollback failed; use the backup inside the .asus-port-opener directory under /jffs/scripts.' >&2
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
        prepare_workdir || die 'Cannot create a private staging directory on JFFS. No firewall rule was changed.'
        if [ "$HAD_FILE" = 1 ]; then
            BACKUP="$WORKDIR/firewall-start.$PROTO-$PORT.bak"
            cp -p "$FILE" "$BACKUP" || { rm -f "$BACKUP"; die 'Cannot back up existing firewall-start.'; }
        fi
        TMP="$WORKDIR/firewall-start.new"
        if [ "$HAD_FILE" = 1 ]; then cp -p "$FILE" "$TMP" || die 'Cannot preserve firewall-start permissions.'; fi
        if [ ! -s "$FILE" ]; then
            printf '#!/bin/sh\n%s\n' "$BLOCK" > "$TMP" || die 'Cannot write firewall-start.'
        elif ! grep -Fqx "$BLOCK" "$FILE"; then
            edit_blocks replace > "$TMP" || die 'Cannot write firewall-start.'
        fi
        chmod u+x "$TMP" && syntax_check "$TMP" || die 'firewall-start did not pass syntax verification.'
        mv -f "$TMP" "$FILE" || die 'Cannot install updated firewall-start.'
        TMP=''
        PERSIST_CHANGED=1
    else
        syntax_check "$FILE" || die 'Existing firewall-start could not be validated; no firewall rule was changed.'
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
    if ! iptables_rule -I; then
        restore_file
        if [ "$MODE" = persistent ] && [ "${old_setting-1}" != 1 ]; then
            ("$NVRAM" set "jffs2_scripts=$old_setting" && "$NVRAM" commit) >/dev/null 2>&1 || :
        fi
        die 'Could not open the port; inspect the router error above.'
    fi
fi
report
if [ -n "$BACKUP" ] && [ -f "$BACKUP" ]; then printf 'BACKUP=%s\n' "$BACKUP"; fi
