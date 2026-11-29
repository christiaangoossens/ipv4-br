#!/bin/sh
# Tests outbound IPv4 through NAT66 and the SIIT-DC translator (docs/outbound.md, Pattern B), in throwaway network
# namespaces. It needs no root, but the kernel must allow unprivileged user namespaces. It uses go, ip, nft, ping,
# sysctl, socat and iperf3.
#
#   client ── nat66 ── border relay (ipv4-br) ── IPv4 server
#
# The client is IPv6-only and connects to the IPv4 server through the SIIT prefix. The NAT66 box rewrites the
# client's address to its one mapped address, and ipv4-br turns that into the mapped IPv4 address.
set -eu

cd "$(dirname "$0")/.."

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

CGO_ENABLED=0 go build -trimpath -o "$work/ipv4-br" .

cat > "$work/config.yaml" <<'EOF'
siit:
  tun: siit0
  prefix: 64:ff9b:1:6449:6:1000::/96
  router: 198.51.100.1
  mappings:
    198.51.100.10: 2001:db8:aaaa::25
EOF

namespaces="--user --map-root-user --net --mount"
if [ "$(id -u)" -eq 0 ]; then
	namespaces="--net --mount"
fi

# The outer namespace is the border relay. ip netns needs its own /run, so it gets a private one.
unshare $namespaces env WORK="$work" PATH="$PATH:/usr/sbin:/sbin" sh -euc '
	mount -t tmpfs tmpfs /run
	ip link set lo up

	server=64:ff9b:1:6449:6:1000:c000:201
	failed=0

	check() {
		if [ "$2" = "$3" ]; then
			echo "ok: $1"
		else
			echo "FAIL: $1: got \"$2\", want \"$3\""
			failed=1
		fi
	}

	# rules loads nftables rules from stdin, and stops the test with a clear message when the kernel refuses them.
	rules() {
		"$@" || { echo "FAIL: nft could not load the rules; are the nf_tables NAT modules available?"; exit 1; }
	}

	# toobig_from pings with a packet of the given size, and prints who answered with Packet Too Big.
	toobig_from() {
		ip netns exec client ping -6 -c 1 -W 2 -M do -s "$1" "$2" 2>&1 | grep "Packet too big" | grep -o "From [0-9a-f:]*" || true
	}

	for ns in client nat66 internet; do
		ip netns add $ns
		ip -n $ns link set lo up
	done

	# The client: IPv6-only, with the NAT66 box as its router.
	ip link add client type veth peer name nat66-in netns nat66
	ip link set client netns client
	ip -n client addr add 2001:db8:cccc::2/64 dev client nodad
	ip -n client link set client up
	ip -n client route add default via 2001:db8:cccc::1

	# The NAT66 box: rewrites traffic to the SIIT prefix to its mapped address, and nothing else.
	ip -n nat66 addr add 2001:db8:cccc::1/64 dev nat66-in nodad
	ip -n nat66 link set nat66-in up
	ip link add nat66 type veth peer name nat66-out netns nat66
	ip -n nat66 addr add 2001:db8:dddd::1/64 dev nat66-out nodad
	ip -n nat66 link set nat66-out up
	ip -n nat66 route add default via 2001:db8:dddd::2
	ip netns exec nat66 sysctl -qw net.ipv6.conf.all.forwarding=1
	rules ip netns exec nat66 nft -f - <<-EOF
		table ip6 nat66 {
			chain postrouting {
				type nat hook postrouting priority srcnat;
				ip6 daddr 64:ff9b:1:6449:6:1000::/96 snat to 2001:db8:aaaa::25
			}
		}
	EOF

	# The border relay: the NAT66 box behind its mapped address, the translator, and the IPv4 internet. The client
	# network is routed too, for native IPv6.
	ip addr add 2001:db8:dddd::2/64 dev nat66 nodad
	ip link set nat66 up
	ip route add 2001:db8:aaaa::25/128 via 2001:db8:dddd::1
	ip route add 2001:db8:cccc::/64 via 2001:db8:dddd::1
	ip link add internet type veth peer name uplink netns internet
	ip addr add 192.0.2.254/24 dev internet
	ip link set internet up
	sysctl -qw net.ipv6.conf.all.forwarding=1 net.ipv4.ip_forward=1

	ip tuntap add dev siit0 mode tun multi_queue
	ip link set siit0 mtu 1280 up
	ip route add 198.51.100.10/32 dev siit0 mtu 1252
	ip -6 route add 64:ff9b:1:6449:6:1000::/96 dev siit0

	# The IPv4 internet: one server that answers with the address it sees the client as.
	ip -n internet addr add 192.0.2.1/24 dev uplink
	ip -n internet link set uplink up
	ip -n internet route add 198.51.100.0/24 via 192.0.2.254
	ip netns exec internet socat TCP4-LISTEN:7009,bind=192.0.2.1,fork,reuseaddr SYSTEM:"echo \$SOCAT_PEERADDR" &
	pids=$!
	ip netns exec internet iperf3 --server --bind 192.0.2.1 >/dev/null &
	pids="$pids $!"

	# A native IPv6 server on the border relay, which must see the client as itself.
	socat TCP6-LISTEN:7010,bind=[2001:db8:dddd::2],fork,reuseaddr SYSTEM:"echo \$SOCAT_PEERADDR" &
	pids="$pids $!"

	"$WORK/ipv4-br" -config "$WORK/config.yaml" -run siit -log-level warn &
	pids="$pids $!"
	trap "kill $pids 2>/dev/null || true" EXIT

	# Retry while the translator and the servers are still starting.
	seen=""
	for attempt in $(seq 50); do
		seen=$(ip netns exec client socat -T 2 - TCP6:[$server]:7009,connect-timeout=1 </dev/null 2>/dev/null || true)
		[ -n "$seen" ] && break
		sleep 0.1
	done
	check "the IPv4 server sees the mapped address" "$seen" 198.51.100.10

	native=$(ip netns exec client socat -T 2 - TCP6:[2001:db8:dddd::2]:7010,connect-timeout=2 </dev/null || true)
	check "native IPv6 keeps the client address" "$native" "[2001:0db8:cccc:0000:0000:0000:0000:0002]"

	transfer() {
		ip netns exec client timeout 20 iperf3 --client $server --bytes 4M "$@" >/dev/null && echo done || echo failed
	}

	# Before any Packet Too Big, so the client starts with full-size packets: these need path MTU discovery through
	# the translator and the NAT66 box, in both directions.
	check "large upload, no MSS clamping" "$(transfer)" done
	check "large download, no MSS clamping" "$(transfer --reverse)" done

	ip netns exec client ping -6 -c 1 -W 2 $server >/dev/null && reply=yes || reply=no
	check "ping" "$reply" yes

	# Too big for siit0: the border relay itself answers with Packet Too Big, which the NAT66 box passes back. The
	# transfers above left the path MTU in the client'"'"'s cache, so forget it first.
	ip -n client -6 route flush cache
	check "Packet Too Big from the border relay" "$(toobig_from 1400 $server)" "From 2001:db8:dddd::2"

	# An ICMPv4 error from the IPv4 side: the translator turns the port unreachable into ICMPv6, and the NAT66 box
	# must match it to the connection to pass it back.
	refused=$(echo x | ip netns exec client socat -T 2 - UDP6:[$server]:9 2>&1 | grep -o "Connection refused" || true)
	check "ICMP error from the IPv4 side" "$refused" "Connection refused"

	rules nft -f - <<-EOF
		table inet siit {
			chain forward {
				type filter hook forward priority mangle;
				oifname "siit0" tcp flags syn tcp option maxseg size set rt mtu counter
			}
		}
	EOF

	check "large upload, with MSS clamping" "$(transfer)" done
	check "large download, with MSS clamping" "$(transfer --reverse)" done

	clamped=$(nft list chain inet siit forward | grep -c "packets [1-9]" || true)
	check "MSS clamping rule used" "$clamped" 1

	exit $failed
'
