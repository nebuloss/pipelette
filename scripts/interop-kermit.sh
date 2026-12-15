#!/usr/bin/env bash
# Kermit interoperability: a real C-Kermit against a built pipelette's
# shell ("kermit -r", "kermit -s"), over raw TCP, telnet and SSH, both
# directions, contents compared. Run it on dev-build:
#
#   scripts/remote.sh scripts/interop-kermit.sh
#
# C-Kermit is not installed: the Debian package is downloaded and
# extracted into the temporary directory (or KERMIT names a binary).
set -euo pipefail

work=$(mktemp -d)
trap 'kill "${pid:-0}" 2>/dev/null || true; wait 2>/dev/null; rm -rf "$work"' EXIT

if [[ -z ${KERMIT:-} ]]; then
	(cd "$work" && apt-get download -q ckermit >/dev/null && dpkg -x ckermit_*.deb ckermit)
	KERMIT=$work/ckermit/usr/bin/kermit
fi
"$KERMIT" -Y -C 'echo \v(herald), exit' </dev/null

go build -o "$work/pipelette" ./cmd/pipelette
ssh-keygen -q -t ed25519 -N '' -C interop -f "$work/id"
pub=$(cat "$work/id.pub")
admin_hash=$(printf 'admin-pw\n' | "$work/pipelette" hash-password)
cat >"$work/pipelette.yaml" <<EOF
state_dir: $work/state
log: { level: debug }
admin:
  listen: "127.0.0.1:18181"
  password: "$admin_hash"
EOF
"$work/pipelette" run -config "$work/pipelette.yaml" 2>"$work/log" &
pid=$!
sleep 1
api="http://127.0.0.1:18181/api"
jar="$work/cookies"
call() { curl -fsS -b "$jar" -c "$jar" -X "$1" -H 'Content-Type: application/json' ${3:+--data "$3"} "$api$2"; }
call POST /login '{"password":"admin-pw"}' >/dev/null
for id in $(call GET /listeners | python3 -c 'import json,sys; print(" ".join(str(l["id"]) for l in json.load(sys.stdin)))'); do
	call DELETE "/listeners/$id"
done
for l in '{"name":"raw","enabled":true,"proto":"raw","addr":"127.0.0.1:15100"}' \
	'{"name":"telnet","enabled":true,"proto":"telnet","addr":"127.0.0.1:12400","options":{"negotiation_timeout_ms":200}}' \
	'{"name":"ssh","enabled":true,"proto":"ssh","addr":"127.0.0.1:12401"}'; do
	id=$(call POST /listeners "$l" | python3 -c 'import json,sys; v=json.load(sys.stdin); print(v["id"])')
	case $l in
	*'"proto":"ssh"'*) call POST "/listeners/$id/accounts" "{\"name\":\"test\",\"password\":\"interop\",\"keys\":[\"$pub\"]}" >/dev/null ;;
	*) call POST "/listeners/$id/accounts" '{"name":"test","password":"interop"}' >/dev/null ;;
	esac
done

# Test files: every byte 0-255 (with runs), 300 KB of random bytes.
python3 -c 'import sys; sys.stdout.buffer.write(bytes(range(256)) + bytes(255-i for i in range(256) for _ in range(5)))' >"$work/every.bin"
head -c 300000 /dev/urandom >"$work/rand.bin"

run() { # name, set host arguments, [extra C-Kermit settings]
	local name=$1 hostargs=$2 extra=${3:-} dir="$work/$1"
	mkdir -p "$dir"
	local signin # raw: login and password; telnet: USER sent, password; ssh: key
	case $name in
	ssh) signin="" ;;
	telnet*) signin=$'input 10 Password:\nif fail exit 1 NO PASSWORD PROMPT\noutput interop\\13' ;;
	*) signin=$'input 10 login:\nif fail exit 1 NO LOGIN PROMPT\noutput test\\13\ninput 10 Password:\nif fail exit 1 NO PASSWORD PROMPT\noutput interop\\13' ;;
	esac
	cat >"$dir/script.ksc" <<EOF
set quiet on
set file type binary
set transfer mode manual
set file collision overwrite
set receive packet-length 9024
set input echo on
$extra
set login userid test
set host $hostargs
if fail exit 1 CONNECT FAILED
$signin
input 10 {\$ }
if fail exit 1 NO SHELL PROMPT
output cd /upload\13
input 5 {\$ }
; Upload: kermit -r on pipelette, SEND here.
output kermit -r\13
input 5 {READY TO RECEIVE}
if fail exit 1 NO KERMIT -R
send $work/every.bin every.bin
if fail exit 1 UPLOAD every.bin FAILED
input 10 {received 1 file}
if fail exit 1 NO UPLOAD RESULT
input 5 {\$ }
output kermit -r\13
input 5 {READY TO RECEIVE}
send $work/rand.bin rand.bin
if fail exit 1 UPLOAD rand.bin FAILED
input 10 {received 1 file (300000 bytes)}
if fail exit 1 NO UPLOAD RESULT
input 5 {\$ }
; SEND at the shell prompt: C-Kermit types "kermit -ir" itself.
send $work/every.bin auto.bin
if fail exit 1 AUTOUPLOAD FAILED
input 10 {received 1 file}
if fail exit 1 NO AUTOUPLOAD RESULT
input 5 {\$ }
; Download what was uploaded, and a seeded file.
output kermit -s every.bin rand.bin /README.txt\13
input 5 {READY TO SEND}
if fail exit 1 NO KERMIT -S
cd $dir
receive
if fail exit 1 DOWNLOAD FAILED
input 10 {sent 3 files}
if fail exit 1 NO DOWNLOAD RESULT
input 5 {\$ }
; -a: under another name.
output kermit -s every.bin -a renamed.bin\13
input 5 {READY TO SEND}
receive
if fail exit 1 DOWNLOAD -a FAILED
input 5 {\$ }
output kermit -s auto.bin\13
input 5 {READY TO SEND}
receive
if fail exit 1 DOWNLOAD auto.bin FAILED
input 5 {\$ }
; Ctrl-C twice cancels.
output kermit -r\13
input 5 {READY TO RECEIVE}
output \3\3
input 5 {cancelled}
if fail exit 1 NOT CANCELLED
input 5 {\$ }
output ls -l\13
input 5 {\$ }
output exit\13
exit 0
EOF
	echo "=== $name: $KERMIT -Y -C \"take $dir/script.ksc\""
	if ! (cd "$dir" && timeout 120 "$KERMIT" -Y -C "take $dir/script.ksc" </dev/null >"$dir/out" 2>&1); then
		echo "FAIL: $name"; tail -40 "$dir/out"; tail -30 "$work/log"; exit 1
	fi
	cmp "$work/every.bin" "$dir/every.bin"
	cmp "$work/rand.bin" "$dir/rand.bin"
	cmp "$work/every.bin" "$dir/renamed.bin"
	cmp "$work/every.bin" "$dir/auto.bin"
	cmp internal/vfs/res/seed/files/README.txt "$dir/README.txt"
	echo "ok   $name: uploaded and downloaded back every.bin ($(stat -c %s "$dir/every.bin") B), rand.bin ($(stat -c %s "$dir/rand.bin") B), README.txt, renamed.bin, auto.bin: identical"
	grep -a -E 'kermit: |rw-' "$dir/out" | tr -d '\r' | sed 's/^/     | /'
}

run raw "127.0.0.1 15100 /raw-socket"
# 7 bits (space parity: 8th-bit prefixing), every control prefixed, the
# arithmetic checks, no repeat counts, no long packets, no attributes.
run raw7 "127.0.0.1 15100 /raw-socket" "set parity space
set prefixing all
set block-check 1
set repeat counts off
set attributes off
set receive packet-length 90
set send packet-length 90"
run raw-check2 "127.0.0.1 15100 /raw-socket" "set block-check 2
set receive packet-length 2000"
run telnet "127.0.0.1 12400 /telnet"
run ssh "/pty ssh -tt -F /dev/null -i $work/id -o IdentitiesOnly=yes -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR -p 12401 test@127.0.0.1"
echo "--- server log: what was negotiated"
grep -E 'Started a Kermit transfer' "$work/log" | sed -E 's/^time=[^ ]+ level=INFO //; s/listener_id=[0-9]+ //; s/remote=[^ ]+ //; s/proto=[^ ]+ //' | sort | uniq -c
echo "retransmissions and NAKs: $(grep -c -E 'Kermit sent a packet again|Kermit sent a NAK' "$work/log" || true)"
