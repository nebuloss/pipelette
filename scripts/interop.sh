#!/usr/bin/env bash
# Interoperability smoke test with real clients (OpenSSH ssh, sftp, scp,
# netcat). Run it on dev-build, where the clients are installed:
#
#   scripts/remote.sh scripts/interop.sh
#
# It builds pipelette, starts it with a throwaway state directory, sets
# up servers on high ports and an account through the admin API, runs
# each client against them and fails on the first unexpected answer.
set -euo pipefail

work=$(mktemp -d)
trap 'kill "${pid:-0}" 2>/dev/null || true; rm -rf "$work"' EXIT

go build -o "$work/pipelette" ./cmd/pipelette
ssh-keygen -q -t ed25519 -N '' -C interop -f "$work/id"
admin_hash=$(printf 'admin-pw\n' | "$work/pipelette" hash-password)
pub=$(cat "$work/id.pub")

cat >"$work/pipelette.yaml" <<EOF
state_dir: $work/state
log: { level: debug }
admin:
  listen: "127.0.0.1:18080"
  password: "$admin_hash"
EOF
"$work/pipelette" check-config -config "$work/pipelette.yaml"
"$work/pipelette" run -config "$work/pipelette.yaml" 2>"$work/log" &
pid=$!
sleep 1

# Everything below is set up through the admin API, as the UI does.
api="http://127.0.0.1:18080/api"
jar="$work/cookies"
call() { # method, path, [json body]
	curl -fsS -b "$jar" -c "$jar" -X "$1" -H 'Content-Type: application/json' ${3:+--data "$3"} "$api$2"
}
ids() { # names... -> their server ids (all servers without names)
	call GET /listeners | python3 -c 'import json,sys; n=sys.argv[1:]; print(" ".join(str(l["id"]) for l in json.load(sys.stdin) if not n or l["name"] in n))' "$@"
}
call POST /login '{"password":"admin-pw"}' >/dev/null
# The seeded servers use the usual low ports: remove them all.
for id in $(ids); do
	call DELETE "/listeners/$id"
done
for l in \
	'{"name":"ssh","enabled":true,"proto":"ssh","addr":"127.0.0.1:12222"}' \
	'{"name":"ssh-legacy","enabled":true,"proto":"ssh","addr":"127.0.0.1:12223","options":{"algorithms":"legacy","key_set":"legacy"}}' \
	'{"name":"telnet","enabled":true,"proto":"telnet","addr":"127.0.0.1:12323","options":{"negotiation_timeout_ms":200}}' \
	'{"name":"raw","enabled":true,"proto":"raw","addr":"127.0.0.1:15000"}' \
	'{"name":"echo","enabled":true,"proto":"echo","addr":"127.0.0.1:15007"}'; do
	read -r id state < <(call POST /listeners "$l" | python3 -c 'import json,sys; v=json.load(sys.stdin); print(v["id"], v["state"])')
	if [[ $state != running ]]; then
		echo "FAIL: server not running: $l" >&2
		tail -n 30 "$work/log" >&2
		exit 1
	fi
	# Each server has its own accounts: test, with the password, and the
	# key on SSH servers; open, without a password; on SSH, keyonly, with
	# the key and no password.
	case $l in
	*'"proto":"ssh"'*)
		call POST "/listeners/$id/accounts" "{\"name\":\"test\",\"password\":\"interop\",\"keys\":[\"$pub\"]}" >/dev/null
		call POST "/listeners/$id/accounts" "{\"name\":\"keyonly\",\"keys\":[\"$pub\"]}" >/dev/null
		;;
	*'"proto":"telnet"'* | *'"proto":"raw"'*) call POST "/listeners/$id/accounts" '{"name":"test","password":"interop"}' >/dev/null ;;
	esac
	case $l in
	*'"proto":"ssh"'* | *'"proto":"telnet"'* | *'"proto":"raw"'*) call POST "/listeners/$id/accounts" '{"name":"open"}' >/dev/null ;;
	esac
done
echo "ok   admin API: servers and accounts created"

ssh_opts=(-F /dev/null -i "$work/id" -o IdentitiesOnly=yes -o StrictHostKeyChecking=no
	-o UserKnownHostsFile="$work/known_hosts" -o BatchMode=yes -o LogLevel=ERROR)

fail() {
	echo "FAIL: $*" >&2
	echo "--- server log" >&2
	tail -n 30 "$work/log" >&2
	exit 1
}

check() { # name, expected substring, actual
	if [[ "$3" != *"$2"* ]]; then
		fail "$1: expected '$2' in: $3"
	fi
	echo "ok   $1"
}

out=$(ssh "${ssh_opts[@]}" -p 12222 test@127.0.0.1 'echo hello from exec')
check "ssh exec" "hello from exec" "$out"

out=$(ssh "${ssh_opts[@]}" -p 12222 test@127.0.0.1 info)
check "ssh info: kex" "ssh.kex" "$out"
check "ssh info: client" "OpenSSH" "$out"

set +e
ssh "${ssh_opts[@]}" -p 12222 test@127.0.0.1 nosuchcommand >/dev/null 2>&1
status=$?
set -e
check "ssh exit status" "127" "$status"

# A pty session driven by script(1), so ssh allocates a terminal.
out=$(printf 'stty\nexit\n' | TERM=vt220 script -qec "ssh ${ssh_opts[*]} -tt -p 12222 test@127.0.0.1" /dev/null)
check "ssh pty shell" "test@pipelette:/\$" "$out"
check "ssh pty modes" "icanon" "$out"

out=$(ssh "${ssh_opts[@]}" -p 12223 -o KexAlgorithms=diffie-hellman-group14-sha1 -o HostKeyAlgorithms=ssh-rsa \
	-o PubkeyAcceptedAlgorithms=+ssh-rsa -o Ciphers=aes128-cbc test@127.0.0.1 info)
check "ssh legacy kex" "diffie-hellman-group14-sha1" "$out"
check "ssh legacy cipher" "aes128-cbc" "$out"

printf 'pipelette interop\n' >"$work/upload.txt"
out=$(sftp "${ssh_opts[@]}" -P 12222 -b - test@127.0.0.1 <<EOF
ls /
put $work/upload.txt /upload/up.txt
get /upload/up.txt $work/back.txt
get /lines.txt $work/lines.txt
EOF
)
check "sftp ls" "README.txt" "$out"
cmp -s "$work/upload.txt" "$work/back.txt" || fail "sftp put/get round trip differs"
echo "ok   sftp put/get"
[[ $(wc -l <"$work/lines.txt") -eq 1000 ]] || fail "sftp get lines.txt"
echo "ok   sftp get"

# scp -O forces the old scp/rcp protocol instead of SFTP.
scp "${ssh_opts[@]}" -O -P 12222 "$work/upload.txt" test@127.0.0.1:/upload/scp.txt
scp "${ssh_opts[@]}" -O -P 12222 test@127.0.0.1:/one-byte "$work/one-byte"
[[ $(cat "$work/one-byte") == x ]] || fail "scp -O download"
echo "ok   scp -O"
scp "${ssh_opts[@]}" -P 12222 test@127.0.0.1:/crlf.txt "$work/crlf.txt"
grep -q $'\r' "$work/crlf.txt" || fail "scp (sftp mode) lost CR"
echo "ok   scp (sftp mode)"

out=$(ssh "${ssh_opts[@]}" -p 12222 -L 17007:anything:7 -N -f -o ExitOnForwardFailure=yes test@127.0.0.1 && sleep 0.5 &&
	printf 'through the tunnel\n' | nc -q1 127.0.0.1 17007 || true)
check "ssh local forward" "through the tunnel" "$out"
pkill -f "17007:anything:7" || true

out=$( (sleep 1; printf 'test\r\n'; sleep 0.5; printf 'interop\r\n'; sleep 1; printf 'info\r\n'; sleep 0.5; printf 'exit\r\n'; sleep 0.3) | nc -q2 127.0.0.1 12323 | tr -d '\000' || true)
check "telnet login" "test@pipelette" "$out"

out=$( (sleep 0.3; printf 'test\r\n'; sleep 1.2; printf 'interop\r\n'; sleep 1.2; printf 'whoami\r\nexit\r\n'; sleep 0.3) | nc -q2 127.0.0.1 15000 || true)
check "raw login" "test" "$out"

# An account without a password: OpenSSH gets in by "none", asked
# nothing (BatchMode, no key offered); sftp and scp too. One with a key
# and no password: the key only.
no_key=(-F /dev/null -o IdentitiesOnly=yes -o PubkeyAuthentication=no -o StrictHostKeyChecking=no
	-o UserKnownHostsFile="$work/known_hosts" -o BatchMode=yes -o LogLevel=ERROR)
out=$(ssh "${no_key[@]}" -p 12222 open@127.0.0.1 'info')
check "ssh no password: none" "none" "$out"
out=$(sftp "${no_key[@]}" -P 12222 -b - open@127.0.0.1 <<<'ls /')
check "sftp no password" "README.txt" "$out"
scp "${no_key[@]}" -P 12222 open@127.0.0.1:/one-byte "$work/open-byte"
[[ $(cat "$work/open-byte") == x ]] || fail "scp no password"
echo "ok   scp no password"
out=$(ssh "${ssh_opts[@]}" -p 12222 keyonly@127.0.0.1 'whoami')
check "ssh key-only: key" "keyonly" "$out"
if ssh "${no_key[@]}" -p 12222 keyonly@127.0.0.1 true 2>/dev/null; then fail "key-only account let in without its key"; fi
echo "ok   ssh key-only: nothing else"

out=$( (sleep 1; printf 'open\r\n'; sleep 1; printf 'whoami\r\n'; sleep 0.5; printf 'exit\r\n'; sleep 0.3) | nc -q2 127.0.0.1 12323 | tr -d '\000' || true)
check "telnet no password" "open@pipelette" "$out"
[[ $out != *Password:* ]] || fail "telnet asked a password of an account without one: $out"

out=$( (sleep 0.3; printf 'open\r\n'; sleep 1; printf 'whoami\r\nexit\r\n'; sleep 0.3) | nc -q2 127.0.0.1 15000 || true)
check "raw no password" "open@pipelette" "$out"
[[ $out != *Password:* ]] || fail "raw asked a password of an account without one: $out"

out=$(printf 'echo me\n' | nc -q1 127.0.0.1 15007)
check "echo service" "echo me" "$out"

# Removing a server closes its port at once.
call DELETE "/listeners/$(ids echo)"
if printf 'x\n' | nc -q1 127.0.0.1 15007 >/dev/null 2>&1; then fail "echo still answers after removal"; fi
echo "ok   admin API: server removed live"

# Kermit has its own script: it fetches C-Kermit and runs its own server.
"$(dirname "$0")/interop-kermit.sh" || fail "kermit"

echo "all interop checks passed"
