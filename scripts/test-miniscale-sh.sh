#!/bin/sh
# Tests miniscale.sh's state handling (save, load, set-aside, locks) under
# BusyBox ash, the shell Onion runs it with. Needs openssl. Run through
#   make shtest
# which runs it in an Alpine container with the repo mounted at /src.
T=$(mktemp -d)
export MINIDECK_APP=$T/app MINIDECK_RUN=$T/run MINIDECK_DEVKEY=$T/devkey MINIDECK_OPENSSL=openssl
mkdir -p "$T/app" "$T/run"
fail=0
check() { if eval "$2"; then echo "ok   $1"; else echo "FAIL $1"; fail=1; fi; }
set -- status
. "${SRC:-/src}/app/miniscale.sh" >/dev/null
OSSL=openssl

ensure_devkey
echo "node state v1" > "$STATE"; mkdir -p "$RUN/ssh"; echo hostkey > "$RUN/ssh/key"

# 1. a normal save round-trips
save_state; check "save succeeds" '[ $? -eq 0 ] && [ -f "$ENC" ]'
check "no temporary files left" '[ ! -e "$ENC.tmp" ] && [ ! -e "$RUN/save.tar" ] && [ ! -e "$RUN/save.chk" ]'
good=$(md5sum < "$ENC")
rm -rf "$RUN/tailscaled.state" "$RUN/ssh"
load_state; check "load restores the files" '[ "$(cat "$STATE")" = "node state v1" ] && [ "$(cat "$RUN/ssh/key")" = hostkey ]'

# 2. a failing tar leaves the good file alone
echo "node state v2" > "$STATE"
tar() { echo partial; return 1; }
save_state; rc=$?
unset -f tar
check "tar failure fails the save" '[ $rc -ne 0 ]'
check "tar failure keeps state.enc" '[ "$(md5sum < "$ENC")" = "$good" ] && [ ! -e "$ENC.tmp" ]'

# 3. an encryption whose output is cut short is caught by the check
mkdir -p "$T/bin"
cat > "$T/bin/badssl" <<'EOF'
#!/bin/sh
openssl "$@" || exit
case " $* " in *" -d "*) ;; *" enc "*)
    for a; do [ "$prev" = -out ] && { head -c 40 "$a" > "$a.x"; mv "$a.x" "$a"; }; prev=$a; done ;;
esac
EOF
chmod +x "$T/bin/badssl"
OSSL=$T/bin/badssl
save_state; rc=$?
OSSL=openssl
check "a cut-short file fails the save" '[ $rc -ne 0 ]'
check "and keeps state.enc" '[ "$(md5sum < "$ENC")" = "$good" ] && [ ! -e "$ENC.tmp" ]'

# 4. save_state doesn't clobber its caller's rc (load_state re-saves)
rc=0; save_state; check "save works again" '[ $? -eq 0 ]'; check "caller rc kept" '[ $rc -eq 0 ]'

# 5. an unreadable state is set aside, never loaded
good=$(md5sum < "$ENC")
rm -rf "$RUN/tailscaled.state" "$RUN/ssh"
mv "$DEVKEY" "$DEVKEY.old"; ensure_devkey   # as if the flash was wiped
load_or_set_aside; rc=$?
check "set-aside succeeds" '[ $rc -eq 0 ]'
check "state.enc moved to state.enc.unreadable" '[ ! -e "$ENC" ] && [ "$(md5sum < "$ENC.unreadable")" = "$good" ]'
check "nothing loaded" '[ ! -e "$STATE" ] && [ ! -e "$RUN/ssh" ]'
echo junk > "$ENC"
load_or_set_aside
check "a second one doesn't overwrite the first" '[ "$(md5sum < "$ENC.unreadable")" = "$good" ] && [ "$(cat "$ENC.unreadable.2")" = junk ]'
check "no state.enc: nothing to do" 'load_or_set_aside'

# 6. a readable one loads
mv "$ENC.unreadable" "$ENC"; mv -f "$DEVKEY.old" "$DEVKEY"
load_or_set_aside
check "readable state loads" '[ -f "$ENC" ] && [ "$(cat "$STATE")" = "node state v2" ]'

# 7. openssl missing: nothing is moved
rm -rf "$RUN/tailscaled.state"
OSSL=/nonexistent/openssl
load_or_set_aside >/dev/null; rc=$?
OSSL=openssl
check "no openssl: fails, keeps state.enc" '[ $rc -ne 0 ] && [ -f "$ENC" ]'

# 8. start exits NOSTATE when the state can't be opened
mv "$DEVKEY" "$DEVKEY.old"
do_start >/dev/null; rc=$?
check "start without the device key exits $NOSTATE" '[ $rc -eq $NOSTATE ]'
ensure_devkey
do_start >/dev/null; rc=$?
check "start with another key exits $NOSTATE" '[ $rc -eq $NOSTATE ] && [ -f "$ENC" ]'

# 9. the saver skips a round while another save holds the lock
LOCK=$T/lock
sleep 30 & holder=$!
mkdir "$LOCK"; echo $holder > "$LOCK/pid"
t0=$(date +%s); lock 2; rc=$?; t1=$(date +%s)
check "lock while held fails after the wait" '[ $rc -ne 0 ] && [ $((t1 - t0)) -le 4 ]'
kill $holder; wait $holder 2>/dev/null
lock 0; check "a dead holder's lock is taken over" '[ $? -eq 0 ]'; unlock

# 10. WireGuard: a config is imported encrypted, opens again only with
# the magic line, and something that isn't one is refused
printf '[Interface]\r\nPrivateKey = aaaa\r\nAddress = 10.0.0.2/32\r\n[Peer]\r\nPublicKey = bbbb\r\n' > "$T/wg0.conf"
cmd_wg_import "$T/wg0.conf" >/dev/null; rc=$?
check "wg-import succeeds" '[ $rc -eq 0 ] && [ -f "$WGENC" ] && [ ! -e "$WGENC.tmp" ]'
check "wg-import keeps no plain copy" '! grep -q aaaa "$WGENC" && [ -z "$(ls "$RUN" | grep wgimp)" ]'
wg_open "$T/out.conf"; rc=$?
check "wg_open gives the config back, without CRs" '[ $rc -eq 0 ] && grep -q "^PrivateKey = aaaa$" "$T/out.conf" && ! grep -q "$(printf "\r")" "$T/out.conf"'
echo "not a config" > "$T/bad.conf"
before=$(md5sum < "$WGENC")
cmd_wg_import "$T/bad.conf" >/dev/null; rc=$?
check "wg-import refuses a non-config" '[ $rc -eq 2 ] && [ "$(md5sum < "$WGENC")" = "$before" ]'
cp "$ENC" "$WGENC" # sealed with the same key, but not a WireGuard config
wg_open "$T/out2.conf"; rc=$?
check "wg_open refuses another sealed file" '[ $rc -ne 0 ] && [ ! -e "$T/out2.conf.d" ]'

# 11. the network switch
check "network defaults to tailscale" '[ "$(cmd_network)" = tailscale ]'
cmd_network wireguard >/dev/null
check "network switches to wireguard" '[ "$(cmd_network)" = wireguard ] && is_wg'
cmd_network tailscale >/dev/null
check "network switches back" '[ "$(cmd_network)" = tailscale ] && [ ! -e "$NETFILE" ]'
cmd_network bogus >/dev/null; rc=$?
check "network refuses others" '[ $rc -eq 2 ]'

# 12. NetBird: its state round-trips encrypted, and a file this device
# can't open is set aside instead of overwritten
mkdir -p "$NBDIR"; echo '{"PrivateKey":"nbkey"}' > "$NBDIR/default.json"
nb_save; rc=$?
check "nb_save succeeds" '[ $rc -eq 0 ] && [ -f "$NBENC" ] && ! grep -q nbkey "$NBENC"'
rm -rf "$NBDIR"
nb_load
check "nb_load restores the state" 'grep -q nbkey "$NBDIR/default.json"'
cp "$ENC" "$NBENC" # sealed with the same key, but not NetBird's
nb_load >/dev/null
check "nb_load sets a foreign file aside" '[ ! -f "$NBENC" ] && [ -f "$NBENC.unreadable" ] && [ -d "$NBDIR" ] && [ ! -f "$NBDIR/default.json" ]'
rm -f "$NBENC.unreadable"
nb_load; rc=$?
check "nb_load without a file starts empty" '[ $rc -eq 0 ] && [ -d "$NBDIR" ]'
cmd_network netbird >/dev/null
check "network switches to netbird" '[ "$(cmd_network)" = netbird ] && is_nb && ! is_wg'
cmd_network tailscale >/dev/null

# 13. helpers a crash left behind (their daemon gone) are stopped before a
# new start runs its own
printf '#!/bin/sh\nwhile :; do sleep 1; done\n' > "$T/bin/miniscale-badge"
chmod +x "$T/bin/miniscale-badge"
mkdir -p "$RUN"; "$T/bin/miniscale-badge" & stray=$!
echo $stray > "$RUN/badge.pid"
sleep 1
kill_orphans
sleep 1
check "a leftover badge is stopped" '! kill -0 $stray 2>/dev/null'
wait $stray 2>/dev/null
# the saver's pid, reused by another miniscale.sh command, is left alone;
# a leftover saver is stopped
printf '#!/bin/sh\nwhile :; do sleep 1; done\n' > "$T/bin/miniscale.sh"
chmod +x "$T/bin/miniscale.sh"
"$T/bin/miniscale.sh" status & other=$!
echo $other > "$RUN/saver.pid"
sleep 1
kill_orphans
sleep 1
check "another miniscale.sh command is not the saver" 'kill -0 $other 2>/dev/null'
kill $other; wait $other 2>/dev/null
"$T/bin/miniscale.sh" saver & stray=$!
echo $stray > "$RUN/saver.pid"
sleep 1
kill_orphans
sleep 1
check "a leftover saver is stopped" '! kill -0 $stray 2>/dev/null'
wait $stray 2>/dev/null

# 14. at boot, NetBird starts only once logged in (it runs logged out only
# for the app to log in)
touch "$AUTO"; echo netbird > "$NETFILE"; rm -f "$NBENC"; : > "$APP/miniscale.log"
sh "${SRC:-/src}/app/miniscale.sh" boot
check "boot skips a NetBird never logged in" '! grep -q "bin/netbird" "$APP/miniscale.log"'
echo x > "$NBENC"
sh "${SRC:-/src}/app/miniscale.sh" boot
check "boot starts a logged-in NetBird" 'grep -q "bin/netbird is missing" "$APP/miniscale.log"'
rm -f "$AUTO" "$NETFILE" "$NBENC"

# 15. the saver saves after a boot start, which leaves no "saved" marker
mkdir -p "$RUN"; rm -f "$RUN/saved" "$ENC"; echo "node state v3" > "$STATE"
saver_round
check "saver saves a state never saved since the start" '[ -f "$ENC" ] && [ -e "$RUN/saved" ]'
good=$(md5sum < "$ENC")
saver_round
check "and not again while it doesn't change" '[ "$(md5sum < "$ENC")" = "$good" ]'
sleep 1; echo "node state v4" > "$STATE"
saver_round
check "a later change is saved" '[ "$(md5sum < "$ENC")" != "$good" ]'
# NetBird: a login made after the start is saved
echo netbird > "$NETFILE"; rm -f "$NBENC" "$RUN/saved"
mkdir -p "$APP/bin"; printf '#!/bin/sh\nexit 0\n' > "$APP/bin/netbird"
chmod +x "$APP/bin/netbird"
( alive() { return 0; }; usleep() { :; }; nb_start >/dev/null 2>&1 )
check "nb_start leaves the saved marker" '[ -e "$RUN/saved" ]'
saver_round
check "a logged-out NetBird isn't saved" '[ ! -f "$NBENC" ]'
sleep 1; echo '{"login":"yes"}' > "$NBDIR/default.json"
saver_round
check "a NetBird login after the start is saved" '[ -f "$NBENC" ]'
rm -rf "$APP/bin" "$NBENC" "$NETFILE"

# 16. the saver trims WireGuard's log too
echo wireguard > "$NETFILE"
i=0; while [ $i -lt 5000 ]; do echo "wg line $i with some padding to fill the log up quickly"; i=$((i+1)); done > "$RUN/wg.log"
saver_round
check "wg.log is trimmed" '[ "$(wc -l < "$RUN/wg.log")" -eq 200 ]'
rm -f "$NETFILE"

# a network that died by itself is started again, but not during a game
# and not twice in 10 minutes
cmd_start() { started=$((started + 1)); }
started=0; CMDTORUN=$T/cmd_to_run.sh; rm -f "$RUN/restarted"
echo 'cd /mnt/SDCARD/RetroArch; ./retroarch -L core.so "/mnt/SDCARD/Roms/GB/a.gb"' > "$CMDTORUN"
restart_after_death >/dev/null
check "no restart while a game runs" '[ $started -eq 0 ] && grep -q "a game is running" "$APP/miniscale.log"'
rm -f "$CMDTORUN"
restart_after_death >/dev/null
check "restarted once it died" '[ $started -eq 1 ]'
restart_after_death >/dev/null
check "not restarted twice in 10 minutes" '[ $started -eq 1 ] && grep -q "stopped twice" "$APP/miniscale.log"'

rm -rf "$T"
exit $fail
