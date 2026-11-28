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
```

```ini
# /etc/systemd/network/siit0.network
[Match]
Name=siit0

[Network]
ConfigureWithoutCarrier=yes
LinkLocalAddressing=no

# Every mapped IPv4 address or prefix, with an MTU of 1260
[Route]
Destination=198.51.100.10/32
MTUBytes=1260

[Route]
Destination=198.51.100.128/28
MTUBytes=1260

# The SIIT prefix
[Route]
Destination=64:ff9b:1:0:0:1::/96
```

In your network, announce the mapped IPv4 addresses to the internet, and route the SIIT prefix to this host. If your routing daemon installs the routes instead, set the same MTU there (in Bird: `krt_mtu = 1260`).

### Why 1260 and 1280

An IPv6 packet is 20 bytes bigger than the same IPv4 packet, and the translator never splits packets. So the IPv4 routes into the tun device have an MTU of 1260: every translated packet then fits in 1280 bytes, which every IPv6 network must carry. You don't need to know anything about the networks of your servers.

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
RestrictAddressFamilies=AF_INET AF_INET6
SystemCallFilter=@system-service
SystemCallArchitectures=native
MemoryDenyWriteExecute=yes
LockPersonality=yes

# Leave CPU for everything else on the host
CPUQuota=200%
CPUWeight=50

[Install]
WantedBy=multi-user.target
```

## Things to know

- **Floods:** `max_pps` caps the packets per second over all mappings, so a flood can't take all the CPU. To keep one flooded address from crowding out the others, also limit per address in your firewall, for example with an nftables meter: `oifname "siit0" meter siit-flood { ip daddr limit rate over 20000/second } drop`.
- **Mail:** give a mail server a mapped address for port 25, and set the reverse DNS (PTR) and SPF records of that address.
- **Reaching a mapped server from inside your network:** use its IPv6 address, never its address in the SIIT prefix. The translator doesn't send packets back into itself (hairpinning, RFC 7757 Section 4), so that path doesn't work.
- **`router`** is this host's own IPv4 address. It's the sender of the ICMP errors the translator makes, so a traceroute shows which host translated. It must not be inside a mapping.
