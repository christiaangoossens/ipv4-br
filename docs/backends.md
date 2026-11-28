# Backend requirements

Your servers stay IPv6-only. To make one reachable for IPv4 visitors through the proxy, you need three things:

1. **Let the replies get back.** Your server answers to the proxy's `proxy_source` addresses, so those have to be routed to the proxy host. Also allow them in the server's firewall.
2. **Set up DNS.** Point the A record of the website to the proxy's listen address, and keep the AAAA record pointing to the server itself. The proxy uses the AAAA record to find your server.
3. **Know who your visitors are.** The visitor's IPv4 address is in the last 32 bits of the address the connection comes from. You can use it in logs, rate limits and blocklists.

   One warning: every IPv4 visitor comes from the same /96, so **block single addresses (/128), never a whole /64**. Blocking a /64 would block every IPv4 visitor at once.

## QUIC

For HTTP/3, also allow UDP from the proxy's addresses in your server's firewall.

Your server has to choose a connection ID of at least 8 bytes, which almost every server does. The proxy uses it to tell real visitors from fake addresses: without one, every QUIC connection ends after 10 seconds, and a shorter one is easy to guess.

If your server lets you, turn off connection migration (the `disable_active_migration` transport parameter; RFC 9000 asks for this when connections can't follow a client to a new address). The proxy can only follow a visitor to a new port, and only while their browser keeps using the same connection ID, as it does when a home router changes the port. It can't follow a move to a new network, or a browser that moves on purpose with a new connection ID. With migration turned off, a visitor who changes networks reconnects right away, instead of waiting for the old connection to time out.

## DTLS

Turn on DTLS cookies in your server, if it has them (a HelloVerifyRequest in DTLS 1.2, or a cookie in the HelloRetryRequest in DTLS 1.3). The proxy passes every packet on, including those from fake addresses, so the cookie is what keeps your server from sending big answers to someone who never asked.

## Encrypted Client Hello (ECH)

ECH works. With ECH, the real website name is encrypted, and the ClientHello shows a public "cover" name instead (the `public_name` from the ECH settings). The proxy sends the visitor to whatever server that cover name points to.

So make sure the cover name's AAAA record points to the server that can decrypt the ECH (or passes it on), and that this server has a valid certificate for the cover name.
