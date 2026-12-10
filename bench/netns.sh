#!/usr/bin/env bash
# Two network namespaces joined by one veth pair, so the benchmark's traffic never touches the host's own network and
# a delay can be put on exactly this link: bash netns.sh up 40   (40 ms each way = 80 ms round trip), bash netns.sh down
set -euo pipefail
case "${1:-}" in
up)
  delay="${2:-0}"
  ip netns add dcp-store 2>/dev/null || true
  ip netns add dcp-agent 2>/dev/null || true
  ip link add dcp-s type veth peer name dcp-a 2>/dev/null || true
  ip link set dcp-s netns dcp-store 2>/dev/null || true
  ip link set dcp-a netns dcp-agent 2>/dev/null || true
  ip -n dcp-store addr replace 10.66.0.1/24 dev dcp-s
  ip -n dcp-agent addr replace 10.66.0.2/24 dev dcp-a
  for ns in dcp-store dcp-agent; do ip -n $ns link set lo up; done
  ip -n dcp-store link set dcp-s up
  ip -n dcp-agent link set dcp-a up
  ip netns exec dcp-store tc qdisc replace dev dcp-s root netem delay "${delay}ms"
  ip netns exec dcp-agent tc qdisc replace dev dcp-a root netem delay "${delay}ms"
  ip netns exec dcp-agent ping -c 3 -q 10.66.0.1 | tail -1
  ;;
down)
  ip netns del dcp-store 2>/dev/null || true
  ip netns del dcp-agent 2>/dev/null || true
  ;;
esac
