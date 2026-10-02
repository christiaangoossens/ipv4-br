# ipv4-br

IPv4 Border Relay for IPv6-only networks: a Linux daemon that gives an IPv6-only network an IPv4 front door
([RFC 6144](https://www.rfc-editor.org/rfc/rfc6144) Scenario 2, "an IPv4 Internet to an IPv6 network").
Every part translates IPv4 clients into IPv6 (NAT46):

- **Name-based proxy:** reads the server name from the TLS ClientHello, looks up its AAAA record and forwards
  the connection to that IPv6 backend, from a source address that embeds the client's IPv4 address.
- **HTTP proxy:** the same, based on the `Host` header (planned).
- **SIIT-DC Border Relay** ([RFC 7755](https://www.rfc-editor.org/rfc/rfc7755)): stateless translation of whole
  IPv4 addresses to IPv6 addresses (planned).

## Usage

Run the binary with `-config` to point to the config file. The default is `/etc/ipv4-br/config.yaml`.

Other flags:

- `-run`: `all` (default) or the name of one service, so each service can run as its own systemd unit.
- `-log-level`: `debug`, `info` (default), `warn` or `error`.

### Development

Run with `go run . -config ./config.yaml`.

## Based on

- [AGWA/snid](https://github.com/AGWA/snid) (MIT): the NAT46 proxy design.

## License

MIT, see [LICENSE.md](LICENSE.md).
