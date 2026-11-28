# Backend requirements

Your servers stay IPv6-only. To make one reachable for IPv4 visitors through the proxy, you need three things:

1. **Let the replies get back.** Your server answers to the proxy's `proxy_source` addresses, so those have to
   be routed to the proxy host. Also allow them in the server's firewall.
2. **Set up DNS.** Point the A record of the website to the proxy's listen address, and keep the AAAA record
   pointing to the server itself. The proxy uses the AAAA record to find your server.
3. **Know who your visitors are.** The visitor's IPv4 address is in the last 32 bits of the address the
   connection comes from. You can use it in logs, rate limits and blocklists.

   One warning: every IPv4 visitor comes from the same /96, so **block single addresses (/128), never a whole
   /64**. Blocking a /64 would block every IPv4 visitor at once.

## Encrypted Client Hello (ECH)

ECH works. With ECH, the real website name is encrypted, and the ClientHello shows a public "cover" name
instead (the `public_name` from the ECH settings). The proxy sends the visitor to whatever server that cover
name points to.

So make sure the cover name's AAAA record points to the server that can decrypt the ECH (or passes it on), and
that this server has a valid certificate for the cover name.
