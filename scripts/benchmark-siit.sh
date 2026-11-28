#!/bin/sh
# Benchmarks the SIIT translator with iperf3, comparing a git ref (default HEAD) with the working tree. It runs in
# throwaway network and mount namespaces like scripts/integration-test.sh, and needs iperf3, jq and taskset. The
# translator gets 2 CPUs, like CPUQuota=200%, and iperf3 the rest, so the host needs at least 3. It runs three
# variants: the ref, the working tree on a multi-queue device, and the working tree on a single-queue device.
#
# Usage: scripts/benchmark-siit.sh [ref]
set -eu

cd "$(dirname "$0")/.."

ref=${1:-HEAD}
bench=$(mktemp -d)
trap 'rm -rf "$bench"' EXIT

mkdir "$bench/ref"
git archive "$ref" | tar -x -C "$bench/ref"
(cd "$bench/ref" && go build -o "$bench/before" .)
go build -o "$bench/after" .

cat > "$bench/config.yaml" <<EOF
siit:
  tun: siit0
  prefix: 64:ff9b:1:6449:6:1000::/96
  router: 198.51.100.1
  mappings:
    198.51.100.10: 2001:db8::1
EOF

namespaces="--user --map-root-user --net --mount"
if [ "$(id -u)" -eq 0 ]; then
	namespaces="--net --mount"
fi

unshare $namespaces sh -euc '
	bench=$1
	last_cpu=$(($(nproc) - 1))

	ip link set lo up
	ip addr add 192.0.2.1/32 dev lo
	ip -6 addr add 2001:db8::1/128 dev lo nodad

	iperf3 -s -B 2001:db8::1 -D --logfile "$bench/iperf-server.log"
	sleep 0.5

	for variant in before after fallback; do
		mode=""
		binary=after
		[ "$variant" = after ] && mode=multi_queue
		[ "$variant" = before ] && binary=before

		ip tuntap add dev siit0 mode tun $mode
		ip link set siit0 mtu 1280 txqueuelen 5000 up
		ip route add 198.51.100.10/32 dev siit0 mtu 1252
		ip -6 route add 64:ff9b:1:6449:6:1000::/96 dev siit0

		GOMAXPROCS=2 taskset -c 0,1 "$bench/$binary" -config "$bench/config.yaml" -run siit -log-level warn &
		translator=$!
		sleep 1

		for run in 1 2 3; do
			tcp=$(taskset -c 2-$last_cpu iperf3 -c 198.51.100.10 -B 192.0.2.1 -P 8 -t 10 -J | jq ".end.sum_received.bits_per_second / 1e6 | floor")
			udp=$(taskset -c 2-$last_cpu iperf3 -c 198.51.100.10 -B 192.0.2.1 -u -b 0 -l 1200 -P 8 -t 10 -J | jq -r "[.end.sum.packets, .end.sum.lost_packets, .end.sum.seconds] | \"\(((.[0] - .[1]) / .[2]) | floor) pps\"")
			echo "$variant run $run: TCP $tcp Mbit/s, UDP $udp delivered"
		done

		kill $translator
		wait $translator || true
		ip link del siit0
	done
' sh "$bench"
