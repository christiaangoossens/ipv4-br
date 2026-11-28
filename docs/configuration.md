# Configuration

The proxy reads `/etc/ipv4-br/config.yaml` by default. It's strict: a misspelled option stops it from starting, so a typo never goes unnoticed.

This example shows every option:

```yaml
# Optional: the DNS server used to look up your servers. Without it, the system's resolver is used.
# Quote it, and don't use a DNS64 server here.
resolver: "[2001:db8::53]:53"

# The IPv6 addresses the proxy connects from; see Deployment
proxy_source: 64:ff9b:1::/96

proxies:
  # Websites, over HTTPS, HTTP/3 and plain HTTP
  - name: web
    listen: [192.0.2.100]
    # TCP ports for TLS
    tls: [443]
    # Optional: TCP ports for plain HTTP, routed by the Host header
    http: [80]
    # Optional: UDP ports for QUIC (HTTP/3) and DTLS, both on the same ports
    udp: [443]
    backends:
      - 2001:db8:aaaa:100::/56

  # Mail, only for the mail server
  - name: mail
    listen: [192.0.2.101]
    tls: [465, 993, 995]
    backends:
      - 2001:db8:aaaa:25::/64
    # Optional: only allow these names. "*.example.com" allows every name ending in .example.com.
    hostnames:
      - mail.example.com
    # Optional: the name to use when a visitor doesn't send one
    default_hostname: mail.example.com

# Optional: connection limits, shown here with their defaults. TCP and UDP each get these limits.
limits:
  max_connections: 10000
  # Per IPv4 address. Everyone behind the same home router or carrier NAT shares one address.
  max_per_client: 1000

# Optional: the SIIT-DC translator, which gives servers their own IPv4 addresses; see SIIT-DC
siit:
  # An existing tun device that belongs to the ipv4-br user
  tun: siit0
  # The IPv6 /96 that the IPv4 internet appears from; the same on every host
  prefix: 64:ff9b:1:0:0:1::/96
  # This host's own IPv4 address, the sender of the translator's ICMP errors; not inside a mapping
  router: 198.51.100.1
  # Optional: the largest IPv6 packet the translator sends, at least 1280 (the default)
  mtu: 1280
  # Optional: packets per second over all mappings, in both directions; no cap when left out
  max_pps: 200000
  # IPv4 address or prefix: IPv6 address or prefix of the same size or larger
  mappings:
    198.51.100.10: 2001:db8:aaaa::25
    198.51.100.128/28: 2001:db8:bbbb:64::/124
```

When you run the proxy on several hosts, only `proxy_source` is different per host (see [Deployment](deployment.md#running-on-several-hosts)).

## Backends

`backends` lists where your servers are. The proxy only connects to addresses in these ranges, so that nobody can use it to reach other places.

**Only list the networks your servers are in.** Never list a NAT64 prefix. Anyone can create a DNS record that points into it, and then the proxy would happily take them anywhere on the IPv4 internet.

As an extra safety net, the proxy always refuses special addresses, whatever `backends` says: loopback, link-local, multicast, NAT64 prefixes (`64:ff9b::/96` and `64:ff9b:1::/48`), and tunnel addresses (Teredo, 6to4 and SRv6).

## Server names

The proxy only accepts real hostnames. A visitor gets a TLS error (`unrecognized_name`) when they:

- send an IP address instead of a name;
- ask for a name that `hostnames` doesn't allow;
- send no name at all, and there's no `default_hostname`.

Over QUIC, the proxy doesn't answer such a visitor at all. Browsers then use TLS over TCP, as they do on networks that block QUIC.

`hostnames` decides where a connection goes, but it isn't access control: it only looks at the first name a visitor sends. Once connected, a visitor can ask your server for other websites it hosts. Without `hostnames`, anyone who can create a DNS record can send visitors to any address in `backends`, on the proxy's ports, so keep `backends` narrow.

## Command-line options

- `-config`: where the config file is.
- `-run`: which part to run, `all` (the default), `proxy` or `siit`. This lets you give each part its own systemd service.
- `-log-level`: how much to log: `debug`, `info` (the default), `warn` or `error`.

  At `info`, every connection is logged with the visitor's address, the website name and the server it went to. If you'd rather not keep that, use `error`.
