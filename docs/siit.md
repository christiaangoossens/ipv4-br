# SIIT-DC

The proxy only works for protocols that say which website they want. For everything else, such as mail on port 25, SSH or a VPN, a server needs its own IPv4 address. SIIT-DC ([RFC 7755](https://www.rfc-editor.org/rfc/rfc7755)) gives it one, while the server itself stays IPv6-only.

## How it works

You give a server an IPv4 address in the `mappings`, for example `198.51.100.10: 2001:db8:aaaa::25`. When a visitor `192.0.2.1` sends a packet to `198.51.100.10`, the translator turns it into an IPv6 packet:

- to the server, `2001:db8:aaaa::25`;
- from the visitor's address built into the SIIT `prefix`: with `prefix: 64:ff9b:1:0:0:1::/96`, that is `64:ff9b:1:0:0:1:c000:201` (`c000:201` is `192.0.2.1` written in hex).

The server answers that address, and the translator turns the answer back into IPv4. It works for any protocol, and the server sees every visitor's real IPv4 address.

The translator keeps no state: every packet is translated on its own. So you can run it on several hosts with the same `prefix` and `mappings`, and it doesn't matter which host a packet passes through, in either direction.

## Setting up the host

ipv4-br reads and writes packets on a tun device that you create, so it needs no special rights. With systemd-networkd, create it like this:

```ini
# /etc/systemd/network/siit0.netdev
[NetDev]
Name=siit0
Kind=tun
MTUBytes=1280

[Tun]
User=ipv4-br
MultiQueue=yes
```

The translator opens one queue on the device for each CPU it may use (see `CPUQuota` below), and the kernel spreads the visitors' connections over them. On a device without `MultiQueue=yes`, the translator still works, but with only one queue, so it uses only one CPU. It logs a warning about this when it starts.

systemd-networkd doesn't change a tun device that already exists. After changing the `.netdev` file, delete the device with `ip link delete siit0` and run `networkctl reload`, or reboot.

```ini
# /etc/systemd/network/siit0.network
[Match]
Name=siit0

[Network]
ConfigureWithoutCarrier=yes
LinkLocalAddressing=no

# Every mapped IPv4 address or prefix, with an MTU of 1252
[Route]
Destination=198.51.100.10/32
MTUBytes=1252

[Route]
Destination=198.51.100.128/28
MTUBytes=1252

# The SIIT prefix
[Route]
Destination=64:ff9b:1:0:0:1::/96
```

In your network, announce the mapped IPv4 addresses to the internet, and route the SIIT prefix to this host. If your routing daemon installs the routes instead, set the same MTU there (in Bird: `krt_mtu = 1252`).

Each queue of the tun device holds only 500 packets while the translator waits for CPU, so give it room for bursts with a `.link` file:

```ini
# /etc/systemd/network/siit0.link
[Match]
OriginalName=siit0

[Link]
TransmitQueueLength=5000
```

### Why 1252 and 1280

An IPv6 packet is 20 bytes bigger than the same IPv4 packet, and a piece of a fragmented packet another 8 bytes, for the IPv6 fragment header. The translator never splits packets itself. So the IPv4 routes into the tun device have an MTU of 1252: every translated packet then fits in 1280 bytes, which every IPv6 network must carry. You don't need to know anything about the networks of your servers.

The MTU goes on the IPv4 routes, not on the device: Linux turns IPv6 off on a device with an MTU below 1280.

Visitors whose packets are too big get an ICMP "fragmentation needed" message and send smaller ones. Some visitors block those messages, so also lower the TCP segment size (MSS clamping), for example with nftables:

```
table inet siit {
	chain forward {
		type filter hook forward priority mangle;
		oifname "siit0" tcp flags syn tcp option maxseg size set rt mtu
	}
}
```

## Running it with systemd

Run the translator as its own service, next to the proxy, with the same binary and config file. It needs no capabilities at all, only the tun device:

```ini
[Unit]
Description=ipv4-br SIIT-DC translator
After=network-online.target

[Service]
User=ipv4-br
ExecStart=/usr/local/bin/ipv4-br -config /etc/ipv4-br/config.yaml -run siit
Restart=always
# Wait a little between tries, in case siit0 doesn't exist yet at boot
RestartSec=2s

CapabilityBoundingSet=
NoNewPrivileges=yes
DevicePolicy=closed
DeviceAllow=/dev/net/tun rw
ProtectSystem=strict
ProtectHome=yes
PrivateTmp=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictNamespaces=yes
# The translator opens no network sockets at all, only the tun device
RestrictAddressFamilies=none
SystemCallFilter=@system-service
SystemCallArchitectures=native
MemoryDenyWriteExecute=yes
LockPersonality=yes
ProtectProc=invisible
ProcSubset=pid
ProtectClock=yes
ProtectHostname=yes
ProtectKernelLogs=yes
RestrictSUIDSGID=yes
RestrictRealtime=yes
RemoveIPC=yes
UMask=0077

# Leave CPU and memory for everything else on the host
CPUQuota=200%
CPUWeight=50
MemoryMax=256M
# Go doesn't see MemoryMax, so tell it to free memory harder as it gets close, instead of being killed
Environment=GOMEMLIMIT=230MiB

[Install]
WantedBy=multi-user.target
```

## Things to know

- **Statistics:** with `-log-level debug`, the translator logs once a minute what happened to the packets in that minute, for example `translated=812345 icmp_errors=12 spoofed=0 dropped=40 over_max_pps=0 write_errors=0`. `spoofed` counts packets with a faked source (see below), and `dropped` counts packets it can't translate, such as unknown protocols, and ICMP errors over their limit of 1,000 per second. If `over_max_pps` grows while you aren't under attack, raise `max_pps`. `write_errors` usually means the kernel's queue on the tun device was full. The same numbers are available as [Prometheus metrics](metrics.md), which need a small change to the unit's sandbox.
- **Logged drops:** the RFCs ask to log two kinds of dropped packets, so the translator logs those at info level, at most one per second: UDP packets with a checksum of zero, which IPv6 doesn't allow (with their addresses and ports), and IPv6 fragments followed by another extension header, which IPv4 can't represent. Other drops are only logged with `-log-level debug`.
- **Floods:** `max_pps` caps the packets per second over all mappings, in both directions, so a flood can't take all the CPU. A flood toward one server also slows down your servers' answers then. To keep one flooded address from crowding out the others, also limit per address in your firewall, for example with an nftables meter: `oifname "siit0" meter siit-flood { ip daddr limit rate over 20000/second } drop`.
- **Faked addresses:** the translator drops IPv4 packets that claim to come from one of your mapped addresses, and IPv6 packets that claim to come from the SIIT prefix. Also filter at the edge of your network: drop IPv4 packets from the internet with your own addresses as the source (BCP 38), and only let packets into `siit0` from the interfaces they should come from. Treat the SIIT prefix like the internet in your servers' ACLs, never as a trusted internal network (RFC 7755 Section 5.1).
- **Mail:** give a mail server a mapped address for port 25, and set the reverse DNS (PTR) and SPF records of that address.
- **Reaching a mapped server from inside your network:** use its IPv6 address, never its address in the SIIT prefix. go-siit doesn't support hairpinning (RFC 7757 Section 4.2), so the server would answer from its real IPv6 address and the connection would fail.
- **`router`** is this host's own IPv4 address. It's the sender of the ICMP errors the translator makes, so a traceroute shows which host translated. It must not be inside a mapping.
