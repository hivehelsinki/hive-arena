#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
history_dir="${1:-history}"
port="${PORT:-8000}"

if [[ "$history_dir" != /* ]]; then
	history_dir="$(pwd)/$history_dir"
fi

tmp_dir="$(mktemp -d)"
server_pid=""
agent_pids=()

cleanup() {
	for pid in "${agent_pids[@]}"; do
		kill "$pid" 2>/dev/null || true
	done
	if [[ -n "$server_pid" ]]; then
		kill "$server_pid" 2>/dev/null || true
		wait "$server_pid" 2>/dev/null || true
	fi
	rm -rf "$tmp_dir"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

mkdir -p "$history_dir"
cd "$repo_root"

echo "Building local server and Go example agent..."
go build -o "$tmp_dir/server" ./server
go build -o "$tmp_dir/agent" ./example-agent-go

"$tmp_dir/server" -p "$port" -dev -history "$history_dir" >"$tmp_dir/server.log" 2>&1 &
server_pid=$!

host="localhost:$port"
for _ in $(seq 1 50); do
	if curl -fsS "http://$host/status" >/dev/null; then
		break
	fi
	sleep 0.1
done
if ! curl -fsS "http://$host/status" >/dev/null; then
	echo "Server did not start at http://$host" >&2
	cat "$tmp_dir/server.log" >&2
	exit 1
fi

game="$(curl -fsS "http://$host/newgame?map=random&players=2")"
game_id="$(python3 -c 'import json,sys; print(json.load(sys.stdin)["id"])' <<<"$game")"
admin_token="$(python3 -c 'import json,sys; print(json.load(sys.stdin)["adminToken"])' <<<"$game")"

echo "Created two-player game $game_id; starting two copies of the example agent."
"$tmp_dir/agent" "$host" "$game_id" SelfPlayA >"$tmp_dir/SelfPlayA.log" 2>&1 &
agent_pids+=("$!")
"$tmp_dir/agent" "$host" "$game_id" SelfPlayB >"$tmp_dir/SelfPlayB.log" 2>&1 &
agent_pids+=("$!")

report="$history_dir/$game_id.json"
echo "Waiting for the game to finish..."
while true; do
	if ! status="$(curl -fsS "http://$host/status")"; then
		echo "Could not read game status from http://$host" >&2
		cat "$tmp_dir/server.log" >&2
		exit 1
	fi
	game_over="$(python3 -c 'import json,sys; game=next((g for g in json.load(sys.stdin)["games"] if g["id"] == sys.argv[1]), None); print(bool(game and game["gameOver"]))' "$game_id" <<<"$status")"
	if [[ "$game_over" == "True" ]]; then
		break
	fi
	sleep 0.25
done

curl -fsS "http://$host/report?id=$game_id" -o "$report"
echo "Replay saved to $report"
echo "Opening the replay at turn 0. Use the arrow keys to step through turns and Space to play."
go run ./viewer --file "$report"