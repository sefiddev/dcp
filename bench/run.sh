#!/usr/bin/env bash
# One full run: the store in its namespace, the harness in the other, at one delay.  bash run.sh 0 1000 50
set -euo pipefail
cd "$(dirname "$0")"
delay="${1:-0}"; n="${2:-1000}"; warm="${3:-50}"; label="rtt$((delay*2))ms-$(date +%Y%m%d-%H%M)"
mkdir -p out
bash netns.sh down; bash netns.sh up "$delay"
ip netns exec dcp-store ./dcp-bench serve -ip 10.66.0.1 -agent 10.66.0.2 -dir out > "out/serve-$label.log" 2>&1 &
spid=$!
sleep 2
ip netns exec dcp-agent ./dcp-bench run -ip 10.66.0.2 -store 10.66.0.1 -dir out -n "$n" -warm "$warm" -label "$label"
kill $spid; bash netns.sh down
{ echo "label=$label n=$n warm=$warm delay_each_way_ms=$delay"; uname -srm; nproc; go version 2>/dev/null || /usr/local/go/bin/go version; grep go-sdk go.mod; } > "out/env-$label.txt"
