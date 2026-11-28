# Deployment

## How the proxy works

Say a visitor with IPv4 address `192.0.2.1` opens `https://www.example.com`, and that name has an A record pointing to the proxy. This is what happens:

1. The visitor connects to the proxy, for example on `192.0.2.100:443`.
2. The proxy reads the first TLS message (the ClientHello) to see which website the visitor wants: `www.example.com`.
3. It looks up the IPv6 address (AAAA record) of that name, and checks that it's one of your servers.
4. It opens a connection to that server over IPv6, and passes everything through in both directions.

The proxy never decrypts anything. The TLS connection runs from the visitor all the way to your server, so your certificates stay on your servers.

Your server sees the visitor's IPv4 address too: the proxy connects from an IPv6 address that has it built in. With `proxy_source: 64:ff9b:1::/96`, the visitor `192.0.2.1` shows up as `64:ff9b:1::c000:201` (`c000:201` is `192.0.2.1` written in hex).

### Plain HTTP

Plain HTTP on port 80 works the same way, with the `Host` header of the visitor's first request instead of the ClientHello. Your server answers just as it does for IPv6 visitors: with a redirect to HTTPS, an HTTP-01 challenge for its certificate, or real content, such as update files. As with HTTPS, browsers open a separate connection for each website name, even when the names point to the same address, so every name reaches its own server. Should a client still send a request for another website over the same connection, it goes to the same server, which can answer with `421 Misdirected Request` to make the client reconnect.

### QUIC (HTTP/3)

QUIC works the same way over UDP. QUIC encrypts its first packets too, but with keys anyone can work out, so the proxy can still read the website name. It then passes the packets on, still encrypted.

A visitor whose home router gives them a new port in the middle of a connection keeps that connection: the proxy recognizes them by the connection ID that your server chose. When the visitor really moves, for example from Wi-Fi to mobile data, the connection breaks and their browser reconnects. To make that quick, see [Backend requirements](backends.md#quic).

### DTLS

DTLS is TLS over UDP, used by some VPNs and IoT protocols. It works on the same `udp` ports as QUIC: the proxy tells them apart by the first byte of the first packet. The DTLS ClientHello isn't encrypted at all, so the proxy reads the website name directly. Unlike for QUIC, the proxy doesn't follow DTLS connection IDs, so a visitor whose home router gives them a new port has to reconnect.

## Choosing a source prefix

`proxy_source` is the block of IPv6 addresses the proxy connects from. Your servers send their replies to these addresses, so the block has to be routed back to the proxy host.

You have two good options:

- **Use the prefix that's meant for this:** `64:ff9b:1::/48` is reserved for translation within your own network (RFC 8215). The public internet filters it out, so it can't leak. Pick a /96 in it that you don't use for anything else, for example `64:ff9b:1::/96`.
- **Use your own addresses:** any /96 that you route to the proxy host works just as well.

See [Backend requirements](backends.md) for what your servers need to do with these addresses.

## Setting up the host

The proxy doesn't change your network settings. You set up these three things yourself, with your normal network configuration:

1. **The listen addresses**, on a network interface or on `lo`.
2. **A local route for `proxy_source`**, so the host accepts the replies from your servers:

   ```sh
   ip -6 route add local 64:ff9b:1::/96 dev lo
   ```

   This makes every address in the /96 an address of the host. A service that listens on `[::]`, such as SSH, can then be reached on all of them, so firewall the /96 to the replies the proxy expects.

3. **A route for `proxy_source` to this host** in the network your servers are in.

It doesn't matter which starts first: the proxy can bind to addresses that aren't there yet.

## Running on several hosts

You can run the proxy on several hosts with the same listen address (anycast), because the hosts don't need to share anything. Two things to keep in mind:

- **Give each host its own `proxy_source`**, and route it to that host. That way, replies from your servers always go back to the host that holds the connection. The rest of the config can be identical.
- **A connection stays on the host it started on**, as long as the routing doesn't change. If it does change halfway through, the connection breaks and the visitor has to reconnect. That's true for any anycast service.
- **Stop announcing when ipv4-br stops**, or a host with a crashed proxy keeps attracting traffic. [Announcing with Bird](bird.md) shows how.

## Running it with systemd

Build a single binary that runs anywhere:

```sh
CGO_ENABLED=0 go build -trimpath
```

The proxy runs fine as a normal user. The only special right it needs is the one to listen on ports below 1024, such as 443. This unit gives it exactly that, and locks the rest down:

```ini
[Unit]
Description=ipv4-br proxy
After=network-online.target

[Service]
User=ipv4-br
ExecStart=/usr/local/bin/ipv4-br -config /etc/ipv4-br/config.yaml -run proxy
Restart=always

AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=yes
PrivateDevices=yes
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
ProtectProc=invisible
ProcSubset=pid
ProtectClock=yes
ProtectHostname=yes
ProtectKernelLogs=yes
RestrictSUIDSGID=yes
RestrictRealtime=yes
RemoveIPC=yes
UMask=0077

# A TCP connection uses about 6 open files and a UDP one 1, with separate limits for each, so keep this at about
# 7 × max_connections
LimitNOFILE=80000

# Leave CPU and memory for everything else on the host
CPUQuota=200%
CPUWeight=50
MemoryMax=1G
# Go doesn't see MemoryMax, so tell it to free memory harder as it gets close, instead of being killed
Environment=GOMEMLIMIT=900MiB

[Install]
WantedBy=multi-user.target
```

The SIIT-DC translator runs as a second service with its own unit, see [SIIT-DC](siit.md#running-it-with-systemd).

## Protecting the host

The proxy protects itself a bit:

- It limits the number of connections, in total and per visitor (see `limits` in the [configuration](configuration.md)). A QUIC or DTLS connection counts as one. TCP and UDP each have their own limits, so a UDP flood from faked addresses can't lock out TCP visitors.
- Visitors get 5 seconds to send their ClientHello, or the proxy hangs up. Once your server has closed its side of a TCP connection, the visitor gets 30 more seconds before the proxy hangs up too.
- A QUIC connection where the visitor never answers your server ends after 10 seconds. That makes it expensive to fill up the limits with packets from fake addresses, though not impossible. An idle QUIC connection ends after 3 minutes.
- The proxy doesn't check DTLS cookies, so it can't tell a real DTLS visitor from a fake address. A DTLS connection only ends after 3 minutes without packets from the visitor. The limits and your firewall still apply.

For more protection against floods, also rate-limit new connections in your firewall (for example with nftables), before they reach the proxy. That matters most for QUIC: unlike TCP, UDP has no handshake that proves a visitor's address is real.

The proxy asks for a 4 MB receive buffer on each UDP port, to ride out bursts while it waits for CPU. Linux caps that at `net.core.rmem_max`, which is often only 208 KB, so raise it:

```sh
sysctl -w net.core.rmem_max=4194304
```

The proxy logs one line per connection, which journald limits to 10,000 lines per 30 seconds by default, and then drops every line of the service, warnings too. If you expect more connections than that, raise `LogRateLimitBurst=` in the unit, or run with `-log-level warn`.

With `-log-level debug`, the proxy also logs once a minute what happened in that minute, one line for TCP and one for UDP, for example:

```
level=INFO msg="connections in the last minute" protocol=udp proxied=1520 refused=37 rejected=12 dial_failed=3 unproven=40 dropped_datagrams=0 open=45
```

- `refused`: connections over a limit. If real visitors hit these, raise the `limits`.
- `rejected`: no ClientHello or request in time, or a name that isn't allowed. Mostly scanners.
- `dial_failed`: the backend couldn't be reached, wasn't allowed, or its name didn't resolve.
- `unproven`: QUIC sessions whose visitor never answered your server, often from faked addresses. Many of these means a flood.
- `dropped_datagrams`: datagrams a busy connection couldn't take in time. Many of these means the proxy is short on CPU.

- `open`: connections open right now.

The same numbers, and more, are available as [Prometheus metrics](metrics.md).
