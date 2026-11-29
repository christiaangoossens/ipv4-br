# Outbound IPv4

ipv4-br is built for IPv4 visitors reaching your IPv6-only servers. This page covers the other direction: your IPv6-only hosts reaching IPv4-only sites, such as a package mirror, an API or GitHub ([RFC 6144](https://www.rfc-editor.org/rfc/rfc6144) Scenario 1).

## The situation

```mermaid
flowchart LR
    V["IPv4 visitors"] -->|"inbound: handled"| BR["ipv4-br host: proxy and SIIT-DC"]
    BR --> N["Your IPv6-only network"]
    N -.->|"outbound: how?"| I["IPv4-only sites"]
```

Your hosts have IPv6 only. A site with only an IPv4 address (an A record, no AAAA record) is out of reach until something translates between IPv6 and IPv4.

## Words used on this page

If you know IPv4 well, most of these have a familiar counterpart.

- **SIIT prefix:** ipv4-br's `prefix`, an IPv6 /96 in which every IPv4 address has an IPv6 twin. With `prefix: 64:ff9b:1:0:0:1::/96`, the twin of `192.0.2.1` is `64:ff9b:1:0:0:1:c000:201` (`c000:201` is `192.0.2.1` written in hex). A packet to the twin goes to the IPv4 address.
- **Mapping:** an entry in ipv4-br's `mappings` that pairs a public IPv4 address with one IPv6 host, such as `198.51.100.10: 2001:db8:aaaa::25`. Like a 1:1 NAT rule in IPv4, it works in both directions.
- **NAT66:** the NAT you know from your IPv4 home router, but from IPv6 to IPv6: many hosts share one address, and the box keeps a table of their connections.
- **NAT64:** a box that shares IPv4 addresses between IPv6 hosts, like a home router that also translates between IPv6 and IPv4.
- **DNS64:** a DNS resolver that answers with the IPv6 twin of the IPv4 address, for names that have only an IPv4 address.
- **CLAT:** a small translator on a host that gives its applications an IPv4 address, and turns their IPv4 traffic into IPv6.
- **Edge Relay:** a translator next to an IPv4-only device that undoes what ipv4-br does, so the device can keep using IPv4.

## What ipv4-br does outbound

ipv4-br helps only hosts that have a mapping. Its [SIIT-DC](siit.md) translator keeps no connection table, so a mapping works in both directions: the server `2001:db8:aaaa::25` with the mapping `198.51.100.10` can also open connections to the IPv4 internet, and they leave from `198.51.100.10`.

A host without a mapping can't use it. SIIT-DC has no shared addresses, so the translator has no IPv4 address to give that host, and drops its packets ([RFC 7755 Section 4.3](https://www.rfc-editor.org/rfc/rfc7755#section-4.3)).

ipv4-br has no NAT64, no DNS64 and no CLAT. The patterns below combine it with tools that do.

## Choosing a pattern

| | A. Mapping per host | B. NAT66 in front | C. Edge Relay | D. Separate NAT64 |
|---|---|---|---|---|
| Best for | a few servers, such as a mail server | many hosts that just need to reach IPv4 sites | a device or app that only speaks IPv4 | many hosts with a lot of outbound traffic |
| Public IPv4 addresses | one per host | one, shared by all hosts (more if ports run out) | one per device | the NAT64 box's own, shared by all hosts |
| Connection table | none | on the NAT66 box | none | on the NAT64 box |
| Extra software | DNS64 | NAT66 (nftables, or your router) and DNS64 | clatd, Jool or TAYGA next to the device | a NAT64 such as Jool, and DNS64 |
| Seen on the IPv4 internet as | the host's own address | the shared address | the device's own address | the shared address |

Most networks use **B** for clients and ordinary servers, and **A** for the few servers that need their own address in both directions, such as mail. **C** is for the odd device that can't do IPv6 at all. **D** does the same as B without ipv4-br: it needs one more tool, but a kernel translator can be faster for a lot of outbound traffic.

## Pattern A: mapping per host

Every host with a mapping can already reach the IPv4 internet. To reach `192.0.2.1`, it sends to `64:ff9b:1:0:0:1:c000:201`, the twin of `192.0.2.1` in the SIIT prefix. That is the same kind of address it already sees IPv4 visitors come from.

```mermaid
flowchart LR
    H["IPv6-only host 2001:db8:aaaa::25"] -->|"to 64:ff9b:1:0:0:1:c000:201"| R["ipv4-br host: SIIT-DC"]
    R -->|"from 198.51.100.10 to 192.0.2.1"| I["IPv4 site 192.0.2.1"]
```

**When:** a server that needs its own IPv4 address anyway, for inbound traffic, a reverse DNS name or an allowlist somewhere. Mail is the usual case.

**Config:** nothing new. The [mapping](configuration.md) you already have works both ways:

```yaml
siit:
  prefix: 64:ff9b:1:0:0:1::/96
  mappings:
    198.51.100.10: 2001:db8:aaaa::25
```

**Routes:** the same as for inbound traffic. The SIIT prefix is routed to your ipv4-br hosts in your own network, and the mapped IPv4 prefixes are announced to the internet (see [Announcing with BIRD](bird.md)).

**DNS:** the host needs a DNS64 resolver that uses the SIIT prefix (see [DNS64](#dns64)), or applications that use the twin addresses directly.

**Test:** from the host,

- `ping 64:ff9b:1:0:0:1:c000:201` reaches `192.0.2.1`;
- with DNS64 in place, `dig AAAA ipv4only.arpa` answers with addresses in the SIIT prefix, such as `64:ff9b:1:0:0:1:c000:aa` ([RFC 7050](https://www.rfc-editor.org/rfc/rfc7050));
- a site that shows your IP address shows `198.51.100.10`.

**Limits:** every host needs its own public IPv4 address, and hosts without a mapping get nothing. For a group of hosts, map a prefix instead of single addresses: with `198.51.100.128/28: 2001:db8:bbbb:64::/124`, the host `2001:db8:bbbb:64::5` leaves as `198.51.100.133`.

## Pattern B: NAT66 in front

A NAT66 box rewrites the source address of your hosts to one IPv6 address, X, but only for traffic to the SIIT prefix. ipv4-br has one mapping, from X to a public IPv4 address, P. Your hosts share P, the way a home network shares one IPv4 address.

In the examples, X is `2001:db8:ffff::64` and P is `198.51.100.20`.

```mermaid
sequenceDiagram
    participant C as Host (IPv6)
    participant N as NAT66 box
    participant R as ipv4-br
    participant S as IPv4 site 192.0.2.1
    C->>N: to 64:ff9b:1:0:0:1:c000:201 (from DNS64)
    N->>R: source rewritten to X = 2001:db8:ffff::64
    R->>S: from P = 198.51.100.20
    S->>R: reply to P
    R->>N: reply to X
    N->>C: reply to the host's own address
```

**When:** many hosts that just need to reach IPv4 sites, and don't need their own IPv4 address.

**ipv4-br config:** one extra mapping, the same on every ipv4-br host:

```yaml
siit:
  mappings:
    198.51.100.20: 2001:db8:ffff::64   # P: X, the NAT66 box's outside address
```

**NAT66 box:** any Linux host or router that your hosts' traffic passes through. With nftables:

```
table ip6 nat66 {
	chain postrouting {
		type nat hook postrouting priority srcnat;
		ip6 daddr 64:ff9b:1:0:0:1::/96 snat to 2001:db8:ffff::64
	}
}
```

Only traffic to the SIIT prefix is rewritten, so native IPv6 traffic keeps the hosts' own addresses. Leave hosts that have their own mapping (Pattern A) out of the rule, so they keep leaving from their own IPv4 address. For the mail server of Pattern A, add `ip6 saddr != 2001:db8:aaaa::25` to the rule.

Use `snat to` with X, not `masquerade`: masquerade picks the address of the outgoing interface, which is usually not X.

**Routes:**

- Your hosts' traffic to the SIIT prefix must pass the NAT66 box. The easiest way is to make the NAT66 box your hosts' router, as your home or office router already is. Otherwise, route the SIIT prefix to the NAT66 box in your network.
- The NAT66 box routes the SIIT prefix on to your ipv4-br hosts.
- X is routed to the NAT66 box, so the answers from ipv4-br come back to it.
- Nothing changes on the internet side: P is part of your announced mapped prefix.

**DNS:** DNS64 with the SIIT prefix (see [DNS64](#dns64)). Your hosts can also learn the prefix from your router (see [PREF64](#pref64)).

**Test:** from a host behind the NAT66 box,

- `ping 64:ff9b:1:0:0:1:c000:201` works;
- a site that shows your IP address shows P;
- on the NAT66 box, `conntrack -L -f ipv6` lists the rewritten connections.

**Limits:**

- The NAT66 box keeps the connection table, so it is a single point of failure for outbound traffic.
- One P gives about 64,000 connections at the same time to one IPv4 site (one address, port and protocol). For more, add more X ↔ P pairs and spread your hosts over them.
- Size the box's connection table (`net.netfilter.nf_conntrack_max`) for all your hosts' connections.
- Only the NAT66 box knows which host used P at a given moment: ipv4-br only sees X. For abuse reports, log the box's connections, for example with `conntrack -E -f ipv6`.
- Throughput is that of ipv4-br's translator; the NAT66 box adds nothing measurable (see [Throughput](#things-to-know)).

**About NAT66:** NAT in IPv6 is generally discouraged ([RFC 4864](https://www.rfc-editor.org/rfc/rfc4864), [RFC 5902](https://www.rfc-editor.org/rfc/rfc5902)), because IPv6 has enough addresses to reach every host directly. Here, the rule only touches traffic to the IPv4 internet: native IPv6 keeps its public addresses. IPv4 traffic needs a shared address anyway, and a standard NAT64 ([RFC 6146](https://www.rfc-editor.org/rfc/rfc6146)) shares it the same way, with a connection table. Pattern B does that sharing on the IPv6 side, before ipv4-br translates. One difference: Linux's NAT doesn't promise the port behaviour RFC 6146 asks for, so some peer-to-peer apps may work less well than through a NAT64.

## Pattern C: Edge Relay

Some devices can't do IPv6 at all: an old appliance, a licence server, an app that only opens IPv4 sockets. An Edge Relay ([RFC 7756](https://www.rfc-editor.org/rfc/rfc7756), "SIIT-DC: Dual Translation Mode") gives such a device a real public IPv4 address across your IPv6-only network. It is a second translator, next to the device, that undoes what ipv4-br does. Nothing is NATed, and neither translator keeps a connection table.

The Edge Relay can run on the device itself (node-based), or on a separate box with the device behind it (network-based). RFC 7756 Sections 3.1 and 3.2 describe both.

In the examples, the device has `198.51.100.30`, and its IPv6 address in the mapping is `2001:db8:cccc::30`.

```mermaid
flowchart LR
    I4["IPv4 internet"] <-->|"IPv4"| BR["ipv4-br host"]
    BR <-->|"IPv6, from the device's mapped address to the SIIT prefix"| N["IPv6-only network"]
    N <--> ER["Edge Relay"]
    ER <-->|"IPv4: the device has 198.51.100.30"| D["IPv4-only device"]
```

```mermaid
sequenceDiagram
    participant D as IPv4-only device
    participant ER as Edge Relay
    participant BR as ipv4-br
    participant S as IPv4 site
    D->>ER: from 198.51.100.30 to 192.0.2.1
    ER->>BR: from 2001:db8:cccc::30 to 64:ff9b:1:0:0:1:c000:201
    BR->>S: from 198.51.100.30 to 192.0.2.1
    S->>BR: reply to 198.51.100.30
    BR->>ER: reply to 2001:db8:cccc::30
    ER->>D: reply to 198.51.100.30
```

It works in both directions: an IPv4 visitor reaches the device on `198.51.100.30` too.

**On ipv4-br:** just the mapping, the same as Pattern A:

```yaml
siit:
  mappings:
    198.51.100.30: 2001:db8:cccc::30
```

**Rules:**

- The Edge Relay has the same mapping as ipv4-br, or the same prefix mapping for a network of devices. RFC 7756 Section 3: the mappings of the device's addresses "MUST also be present" in the Edge Relay.
- The Edge Relay uses ipv4-br's `prefix` as its translation prefix, and that prefix is routed to your ipv4-br hosts.
- `2001:db8:cccc::30` is routed to the Edge Relay.
- MTU: give the device's IPv4 side an MTU of 1260 with ipv4-br's default `mtu` of 1280: 20 bytes less, for the bigger IPv6 header (RFC 7756 Section 4.2).

The Edge Relay itself can be clatd, Jool or TAYGA. go-clat can't be one: it is a CLAT that picks its own addresses, with no setting for a mapping (see [CLAT](#clat)).

### clatd (node-based)

[clatd](https://github.com/toreanderson/clatd) is "a CLAT / SIIT-DC Edge Relay implementation for Linux". It uses TAYGA (or the nat46 kernel module) for the translation. Its README says to set three options "to mirror the SIIT-DC Border Relay's configuration":

```
# /etc/clatd.conf
clat-v4-addr=198.51.100.30
clat-v6-addr=2001:db8:cccc::30
plat-prefix=64:ff9b:1:0:0:1::/96
```

Its IPv4 default route gets an MTU of 1260 by default (`v4-defaultroute-mtu`). Leave `ctmark` unset: the README says it "is incompatible with using clatd as a SIIT-DC Edge Relay".

### Jool (network-based)

[Jool](https://nicmx.github.io/Jool/en/siit-dc-2xlat.html) is a Linux kernel module, installed separately. Its SIIT-DC dual translation example runs it on a separate box. With this page's addresses:

```sh
sysctl -w net.ipv4.conf.all.forwarding=1
sysctl -w net.ipv6.conf.all.forwarding=1

modprobe jool_siit
jool_siit instance add --netfilter --pool6 64:ff9b:1:0:0:1::/96
jool_siit eamt add 198.51.100.30 2001:db8:cccc::30
```

`pool6` is the SIIT prefix, and the `eamt` entry is the mapping.

### TAYGA (either)

[TAYGA](https://github.com/apalrd/tayga) runs in userspace on a tun device. Its documentation describes both a node-based and a network-based Edge Relay. In `tayga.conf`, `prefix` is the SIIT prefix and `map` is the mapping:

```
tun-device nat64
ipv4-addr 192.0.0.2
ipv6-addr 2001:db8:cccc::31
prefix 64:ff9b:1:0:0:1::/96
map 198.51.100.30 2001:db8:cccc::30
```

`ipv4-addr` and `ipv6-addr` are TAYGA's own addresses, the senders of its ICMP errors. Set `ipv6-addr` to an address outside the SIIT prefix that is routed to the Edge Relay: without it, TAYGA makes one up inside the SIIT prefix, and ipv4-br drops its errors as faked. See `man tayga.conf` for the routes and the tun device.

## Pattern D: separate NAT64

A NAT64 box shares its own IPv4 addresses between your hosts, and translates in the same step. ipv4-br isn't used for this outbound traffic; it stays in place for inbound traffic and for Pattern A.

The NAT64 gets its own prefix, different from ipv4-br's `prefix`. In the examples, that is the well-known `64:ff9b::/96`, so the twin of `192.0.2.1` is `64:ff9b::c000:201`.

```mermaid
sequenceDiagram
    participant C as Host (IPv6)
    participant J as NAT64 box
    participant S as IPv4 site 192.0.2.1
    C->>J: to 64:ff9b::c000:201 (from DNS64)
    J->>S: from the NAT64 box's IPv4 address
    S->>J: reply
    J->>C: reply to the host's own address
```

**When:** many hosts with a lot of outbound traffic. ipv4-br translates in userspace; a translator in the kernel can be faster.

**NAT64 box:** we recommend [Jool](https://nicmx.github.io/Jool/en/run-nat64.html). It runs in the Linux kernel, as a module you install with DKMS. A minimal setup:

```sh
modprobe jool
jool instance add "example" --netfilter --pool6 64:ff9b::/96
```

Without a [pool4](https://nicmx.github.io/Jool/en/usr-flags-pool4.html), Jool shares the box's own IPv4 addresses, on ports 61001–65535. Add a pool4 with more ports or addresses for many hosts.

Mainline Linux has no NAT64 of its own. Other options are TAYGA with a `dynamic-pool` and IPv4 NAT behind it, the `os-tayga` plugin on OPNsense, and `af-to` in OpenBSD's pf.

**Routes:** route the NAT64 prefix to the NAT64 box in your network. The box needs IPv4 connectivity of its own.

**DNS:** DNS64 and PREF64 with the NAT64's prefix (see [DNS64](#dns64)). Hosts of Pattern A need a DNS64 that uses ipv4-br's prefix, or they leave through the NAT64 instead of from their own address. Never list the NAT64's prefix in the proxy's `backends`.

**Test:** from a host,

- `ping 64:ff9b::c000:201` reaches `192.0.2.1`;
- a site that shows your IP address shows the NAT64 box's IPv4 address.

**Limits:** the NAT64 box keeps the connection table, so it is a single point of failure for outbound traffic, as in Pattern B.

## DNS64, PREF64 and CLAT

Your hosts need to know which addresses lead to IPv4 sites. DNS64 does that for names, PREF64 tells hosts the SIIT prefix, and a CLAT covers applications that use IPv4 addresses directly.

### DNS64

A DNS64 resolver makes up an AAAA record for a name that only has an A record: it answers with the IPv4 address's twin in the SIIT prefix. Your hosts then connect over IPv6 without knowing it is an IPv4 site. Names that have a real AAAA record are left alone.

DNS64 only picks the address. Where the packets go depends on how you route the SIIT prefix:

| Pattern | DNS64 prefix | Route the SIIT prefix from your hosts to |
|---|---|---|
| A | ipv4-br's `prefix` | your ipv4-br hosts |
| B | ipv4-br's `prefix` | the NAT66 box, which routes it on to your ipv4-br hosts |
| C | none: the device uses ordinary IPv4 DNS | your ipv4-br hosts, from the Edge Relay |
| D | the NAT64's prefix | the NAT64 box |

A and B use the same resolver and the same prefix; only the route differs. If you use both in one network, the NAT66 box is usually the router of all your hosts, and the rule in Pattern B leaves the hosts of Pattern A out.

Don't use the well-known `64:ff9b::/96` unless ipv4-br's prefix is that.

Snippets with the example prefix:

**Unbound** ([manual](https://unbound.docs.nlnetlabs.nl/en/latest/manpages/unbound.conf.html)):

```
server:
    module-config: "dns64 validator iterator"
    dns64-prefix: 64:ff9b:1:0:0:1::/96
```

**BIND** ([reference](https://bind9.readthedocs.io/en/latest/reference.html)):

```
options {
    dns64 64:ff9b:1:0:0:1::/96 { };
};
```

**CoreDNS** ([dns64 plugin](https://coredns.io/plugins/dns64/)):

```
. {
    dns64 64:ff9b:1:0:0:1::/96
    forward . 2001:db8::53
}
```

`forward` points to the resolver CoreDNS asks. CoreDNS only makes up AAAA records for queries that arrive over IPv6.

**Knot Resolver** ([DNS64](https://www.knot-resolver.cz/documentation/latest/config-dns64.html)):

```yaml
dns64:
  enable: true
  prefix: 64:ff9b:1:0:0:1::/96
```

Things to know:

- **Only for IPv6-only hosts.** Hosts that also have IPv4 should use a normal resolver.
- **Not ipv4-br's own `resolver`.** The proxy needs real AAAA records to find your servers; see [Configuration](configuration.md).
- **Never add the SIIT prefix to the proxy's `backends`.** See [Configuration](configuration.md#backends).

### PREF64

Your router can also announce the SIIT prefix in its Router Advertisements, the messages that let hosts set up IPv6 by themselves ([RFC 8781](https://www.rfc-editor.org/rfc/rfc8781)). A CLAT uses it. With systemd-networkd on the router:

```ini
[Network]
IPv6SendRA=yes

[IPv6PREF64Prefix]
Prefix=64:ff9b:1:0:0:1::/96
```

### CLAT

DNS64 only helps applications that look up names. Applications that use an IPv4 address directly (such as `http://192.0.2.1/`), or that only open IPv4 sockets, need a CLAT on the host ([464XLAT, RFC 6877](https://www.rfc-editor.org/rfc/rfc6877)). It gives the host a private IPv4 address, and turns its IPv4 traffic into IPv6 toward the twin addresses.

A CLAT normally picks its own IPv6 address, which has no mapping, so ipv4-br alone can't serve it. It needs something on the other end that shares IPv4 addresses between hosts (called the PLAT in 464XLAT). Behind the NAT66 box of Pattern B it works: the CLAT uses the SIIT prefix, and the NAT66 box gives its traffic the shared address. The NAT64 of Pattern D works too, with the NAT64's prefix.

CLATs for Linux:

- [go-clat](https://github.com/christiaangoossens/go-clat): finds the prefix through DNS64 by itself, or takes it with `-nat64-prefix 64:ff9b:1:0:0:1::/96`.
- [clatd](https://github.com/toreanderson/clatd): finds the prefix through DNS64, or PREF64 via systemd-networkd.
- NetworkManager 1.58 and later has a CLAT built in, off by default (the `ipv4.clat` setting).

Other operating systems have their own CLATs; check your system's documentation.

## Things to know

- **MTU:** ipv4-br sends IPv6 packets of at most its `mtu` (1280 bytes by default). A host that sends a larger packet gets a "packet too big" message, also through the NAT66 box of Pattern B. The MSS clamping on `siit0` from [SIIT-DC](siit.md#why-1252-and-1280) covers outbound connections too, for when someone on the path blocks those messages.
- **Throughput:** ipv4-br translates in userspace. It generally handles 1 Gbit/s and more, the same in Patterns A and B, but a translator in the kernel can be faster. For a lot of outbound traffic, use Pattern D.
- **Mail:** send mail from a host with its own mapping (Pattern A), and set the PTR and SPF records of its IPv4 address. Through Pattern B, all your hosts share one address and one reputation.
- **Several ipv4-br hosts:** the translator keeps no connection table, so outbound packets and their answers may pass through different ipv4-br hosts. Only the NAT66 box of Pattern B and the NAT64 box of Pattern D keep state.
- **Security:** treat the SIIT prefix and the NAT64 prefix as the internet in your firewalls, also on the NAT66 box. At the edge of your network, drop packets from the internet that claim to come from your own addresses (BCP 38), as in [SIIT-DC](siit.md#things-to-know).
