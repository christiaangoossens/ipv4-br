#!/bin/sh
# Runs the end-to-end proxy test in throwaway network and mount namespaces, which mirror a proxy host: a client
# address, the listen address and a backend on lo, the local route for the proxy source prefix, and a hosts file
# with the backend's name. It leaves the host untouched, and needs no root: without it, a user namespace gives the
# rights to create the others.
set -eu

cd "$(dirname "$0")/.."

# The namespace has no internet, so fetch the modules first
go mod download

namespaces="--user --map-root-user --net --mount"
if [ "$(id -u)" -eq 0 ]; then
	namespaces="--net --mount"
fi

exec unshare $namespaces sh -euc '
	ip link set lo up
	ip addr add 192.0.2.1/32 dev lo
	ip addr add 192.0.2.100/32 dev lo
	ip -6 addr add 2001:db8::1/128 dev lo nodad
	ip -6 addr add 2001:db8:bbbb:64::5/128 dev lo nodad
	ip -6 route add local 64:ff9b:1:6449:6:2001::/96 dev lo

	# The SIIT translator: the mapped IPv4 address and the SIIT prefix go into its tun device. The 1252 MTU is on the
	# IPv4 route, because Linux turns IPv6 off on a device with an MTU below 1280.
	ip tuntap add dev siit0 mode tun multi_queue
	ip link set siit0 mtu 1280 up
	ip route add 198.51.100.10/32 dev siit0 mtu 1252
	ip route add 198.51.100.128/28 dev siit0 mtu 1252
	ip -6 route add 64:ff9b:1:6449:6:1000::/96 dev siit0

	hosts=$(mktemp)
	echo "2001:db8::1 www.example.com" > "$hosts"
	mount --bind "$hosts" /etc/hosts

	IPV4BR_INTEGRATION=1 go test -count=1 -run TestIntegration -v ./internal/proxy ./internal/siitdc
'
