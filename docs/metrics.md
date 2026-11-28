# Metrics

ipv4-br serves Prometheus metrics over HTTP when started with `-metrics`. The endpoint is off by default.

## Setup

Add the flag to `ExecStart=` of each unit, with its own port:

| Unit | Flag |
|---|---|
| `ipv4-br-proxy.service` | `-metrics [::1]:10081` |
| `ipv4-br-siit.service` | `-metrics [::1]:10082` |

With `-run all`, one endpoint serves both. Metrics are at `/metrics`.

The proxy unit needs no other changes. The SIIT unit blocks all network access by default; allow the metrics port, and only from the host itself:

```ini
RestrictAddressFamilies=AF_INET6
IPAddressDeny=any
IPAddressAllow=localhost
```

Scrape it from Prometheus on the same host, or listen on an address your Prometheus can reach and adjust `IPAddressAllow=` to that address. The endpoint has no authentication: never expose it to the internet.

## Proxy

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `ipv4br_proxy_connections_total` | counter | `proxy`, `protocol`, `result` | Connections by result: `proxied`, `refused` (over a limit), `rejected` (no usable name in time), `dial_failed`, `unproven` (QUIC visitor never answered the backend). |
| `ipv4br_proxy_bytes_total` | counter | `proxy`, `protocol`, `direction` | Bytes passed on, `from_client` or `to_client`. TCP is counted when the connection closes. |
| `ipv4br_proxy_backend_dials_total` | counter | `proxy`, `protocol` | Connection attempts to backends, including the DNS lookup. |
| `ipv4br_proxy_backend_dial_seconds_total` | counter | `proxy`, `protocol` | Time spent on those attempts. Divide by the previous metric for the average. |
| `ipv4br_proxy_dropped_datagrams_total` | counter | `proxy`, `protocol` | UDP datagrams dropped because a connection couldn't keep up. |
| `ipv4br_proxy_open_connections` | gauge | `protocol` | Open connections over all proxies. |
| `ipv4br_proxy_max_connections` | gauge | | The `max_connections` limit, for TCP and UDP each. |

`protocol` is `tcp` (TLS and HTTP) or `udp` (QUIC and DTLS). `proxy` is the `name` from the configuration.

## SIIT-DC

| Metric | Type | Labels | Meaning |
|---|---|---|---|
| `ipv4br_siit_packets_total` | counter | `direction`, `result` | Packets by result: `translated`, `icmp_error` (answered with an ICMP error), `spoofed` (faked source), `dropped` (can't be translated). |
| `ipv4br_siit_bytes_total` | counter | `direction` | Bytes of translated packets, as they came in. |
| `ipv4br_siit_over_max_pps_total` | counter | | Packets dropped by `max_pps`. |
| `ipv4br_siit_write_errors_total` | counter | | Packets the tun device didn't take, usually because its queue was full. |
| `ipv4br_siit_queues` | gauge | | Tun queues in use, one per CPU. 1 means the device isn't multi-queue. |
| `ipv4br_siit_mappings` | gauge | | Configured mappings. |
| `ipv4br_siit_max_pps` | gauge | | The `max_pps` setting, 0 for no limit. |

`direction` is `ipv4_to_ipv6` or `ipv6_to_ipv4`, or `unknown` for dropped packets that are neither.

## Process

| Metric | Meaning |
|---|---|
| `ipv4br_build_info` | Always 1, with the ipv4-br and Go versions as labels. |
| `process_cpu_seconds_total` | CPU time used. |
| `process_open_fds`, `process_max_fds` | Open file descriptors, and the limit (`LimitNOFILE=`). |
| `process_start_time_seconds` | Start time, for spotting restarts. |
| `go_gomaxprocs` | CPUs Go uses, which follows `CPUQuota=`. |
| `process_resident_memory_bytes` | Memory in RAM. Compare with `MemoryMax=`. |
| `go_memory_bytes` | Memory held by the Go runtime. Compare with `GOMEMLIMIT`. |
| `go_goroutines`, `go_gc_cycles_total` | Goroutines, and garbage collections. |

## Grafana

[contrib/grafana-dashboard.json](../contrib/grafana-dashboard.json) is a dashboard with rows for the proxy, SIIT-DC and the process. Import it in Grafana under Dashboards → New → Import, and pick your Prometheus data source. It filters by border relay (the `instance` label without its port, so both services of a host are selected together), and optionally by proxy name.

## Alerts

Some starting points:

| Condition | Expression |
|---|---|
| Visitors refused by the limits | `rate(ipv4br_proxy_connections_total{result="refused"}[5m]) > 0` |
| Near the connection limit | `ipv4br_proxy_open_connections / on(instance) group_left ipv4br_proxy_max_connections > 0.8` |
| Translator at `max_pps` | `rate(ipv4br_siit_over_max_pps_total[5m]) > 0` |
| Tun queue full | `rate(ipv4br_siit_write_errors_total[5m]) > 0` |
| Tun device not multi-queue | `ipv4br_siit_queues == 1 and on(instance) go_gomaxprocs > 1` |
| Service restarting | `changes(process_start_time_seconds[1h]) > 2` |
