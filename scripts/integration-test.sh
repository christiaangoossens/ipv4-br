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
	ip -6 route add local 64:ff9b:1:6449:6:2001::/96 dev lo

	hosts=$(mktemp)
	echo "2001:db8::1 www.example.com" > "$hosts"
	mount --bind "$hosts" /etc/hosts

	IPV4BR_INTEGRATION=1 go test -count=1 -run TestIntegration -v ./internal/proxy
'
