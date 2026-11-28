# Announcing with BIRD

ipv4-br doesn't manage routes. This page shows how to announce its prefixes with BIRD, and how to withdraw them when ipv4-br stops, so a host with a failed service stops attracting traffic. The configuration works with BIRD 2 and BIRD 3.

Addresses are those of the [configuration example](configuration.md). The units are assumed to be named `ipv4-br-proxy.service` and `ipv4-br-siit.service`.

## Prefixes

| Prefix | Example | Announce to | Per host |
|---|---|---|---|
| Proxy listen addresses | `192.0.2.0/24` | upstreams (eBGP) | same |
| SIIT mappings | `198.51.100.0/24` | upstreams (eBGP) | same |
| SIIT prefix | `64:ff9b:1:0:0:1::/96` | own network (iBGP/OSPF) | same |
| `proxy_source` | `64:ff9b:1::/96` | own network (iBGP/OSPF) | unique |

IPv4 prefixes longer than /24 are filtered on the internet: announce the covering /24.

## Withdrawing on failure

BIRD removes a static route through an interface while that interface is down. A dummy interface `ipv4br0` is brought up only while both services run.

```ini
# /etc/systemd/network/ipv4br0.netdev
[NetDev]
Name=ipv4br0
Kind=dummy
```

```ini
# /etc/systemd/network/ipv4br0.network
[Match]
Name=ipv4br0

[Network]
# Link state is managed by ipv4-br-announce.service
ActivationPolicy=manual
LinkLocalAddressing=no
```

```ini
# /etc/systemd/system/ipv4-br-announce.service
[Unit]
Description=Announce the ipv4-br routes
BindsTo=ipv4-br-proxy.service ipv4-br-siit.service
After=ipv4-br-proxy.service ipv4-br-siit.service

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/sbin/ip link set ipv4br0 up
ExecStop=/usr/sbin/ip link set ipv4br0 down
```

Add to the `[Unit]` section of both service units, so a restart brings the announcement back:

```ini
Wants=ipv4-br-announce.service
```

On a host without SIIT-DC, remove `ipv4-br-siit.service` from the announce unit and the SIIT routes from BIRD.

## BIRD configuration

```
protocol device {}

protocol static ipv4_br4 {
	ipv4;
	route 192.0.2.0/24 via "ipv4br0";		# proxy listen addresses
	route 198.51.100.0/24 via "ipv4br0";		# SIIT mappings
}

protocol static ipv4_br6 {
	ipv6;
	route 64:ff9b:1:0:0:1::/96 via "ipv4br0";	# SIIT prefix
	route 64:ff9b:1::/96 via "ipv4br0";		# proxy_source of this host
}
```

These routes only drive the announcements. **Do not export them to the kernel**: they would take precedence over the routes into `siit0` and `lo`, and traffic would no longer reach ipv4-br.

```
protocol kernel {
	ipv4 { export where proto != "ipv4_br4"; };
}

protocol kernel {
	ipv6 { export where proto != "ipv4_br6"; };
}
```

Upstreams:

```
protocol bgp upstream {
	local as 64496;
	neighbor 203.0.113.1 as 64497;
	ipv4 {
		import none;	# your import policy
		export where proto = "ipv4_br4";
	};
}
```

Own network (with OSPF, use the same `export` in the `ipv6` channel):

```
protocol bgp core {
	local as 64496;
	neighbor 2001:db8:ffff::1 as 64496;
	ipv6 {
		import all;
		export where proto = "ipv4_br6";
		next hop self;
	};
}
```

## Verification

```sh
systemctl stop ipv4-br-proxy
birdc show route protocol ipv4_br4	# no routes
systemctl start ipv4-br-proxy
birdc show route protocol ipv4_br4	# routes are back
```

## Maintenance

A restart drops open connections. Withdraw the host first:

```sh
systemctl stop ipv4-br-announce
sleep 60
systemctl restart ipv4-br-proxy ipv4-br-siit	# also restarts ipv4-br-announce
```
