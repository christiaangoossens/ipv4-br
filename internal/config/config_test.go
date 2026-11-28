package config

import (
	"net/netip"
	"strings"
	"testing"
)

const validConfig = `
resolver: "[2001:db8::53]:53"
proxy_source: 64:ff9b:1:6449:6:2001::/96

proxies:
  - name: web
    listen: [192.0.2.100]
    tls: [443]
    http: [80]
    udp: [443]
    backends:
      - 2001:db8:aaaa::/48
      - 2001:db8:bbbb::/48

  - name: mail
    listen: [192.0.2.101]
    tls: [465, 993]
    backends:
      - 2001:db8:aaaa:25::/64
    hostnames:
      - mail.example.com
      - "*.mail.example.com"
    default_hostname: mail.example.com

siit:
  tun: siit0
  prefix: 64:ff9b:1:6449:6:1000::/96
  router: 198.51.100.1
  max_pps: 1000
  mappings:
    198.51.100.10: 2001:db8:aaaa::25
    198.51.100.128/28: 2001:db8:bbbb:64::/124
`

func TestParseValid(t *testing.T) {
	cfg, err := Parse([]byte(validConfig))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if want := netip.MustParseAddrPort("[2001:db8::53]:53"); cfg.Resolver != want {
		t.Errorf("Resolver = %v, want %v", cfg.Resolver, want)
	}
	if want := netip.MustParsePrefix("64:ff9b:1:6449:6:2001::/96"); cfg.ProxySource != want {
		t.Errorf("ProxySource = %v, want %v", cfg.ProxySource, want)
	}
	if len(cfg.Proxies) != 2 {
		t.Fatalf("got %d proxies, want 2", len(cfg.Proxies))
	}

	web := cfg.Proxies[0]
	if len(web.UDPPorts) != 1 || web.UDPPorts[0] != 443 {
		t.Errorf("web UDPPorts = %v, want [443]", web.UDPPorts)
	}
	if len(web.HTTPPorts) != 1 || web.HTTPPorts[0] != 80 {
		t.Errorf("web HTTPPorts = %v, want [80]", web.HTTPPorts)
	}

	mail := cfg.Proxies[1]
	if mail.Name != "mail" || len(mail.TLSPorts) != 2 || mail.TLSPorts[1] != 993 {
		t.Errorf("mail proxy parsed wrong: %+v", mail)
	}
	if mail.DefaultHostname != "mail.example.com" {
		t.Errorf("DefaultHostname = %q", mail.DefaultHostname)
	}

	translator, err := cfg.SIIT.Translator()
	if err != nil {
		t.Fatalf("Translator: %v", err)
	}
	if len(translator.EAMTable) != 2 || translator.MTU != 0 || cfg.SIIT.MaxPPS != 1000 {
		t.Errorf("siit parsed wrong: %+v, %+v", cfg.SIIT, translator)
	}
}

func TestParseDefaults(t *testing.T) {
	cfg, err := Parse([]byte(validConfig))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if cfg.Limits.MaxConnections != DefaultMaxConnections {
		t.Errorf("MaxConnections = %d, want default %d", cfg.Limits.MaxConnections, DefaultMaxConnections)
	}
	if cfg.Limits.MaxPerClient != DefaultMaxPerClient {
		t.Errorf("MaxPerClient = %d, want default %d", cfg.Limits.MaxPerClient, DefaultMaxPerClient)
	}
}

func TestParseOptionalResolver(t *testing.T) {
	data := strings.Replace(validConfig, `resolver: "[2001:db8::53]:53"`, "", 1)

	cfg, err := Parse([]byte(data))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	if cfg.Resolver.IsValid() {
		t.Errorf("Resolver = %v, want unset", cfg.Resolver)
	}
}

func TestLoadExampleConfig(t *testing.T) {
	if _, err := Load("../../config.yaml"); err != nil {
		t.Errorf("the example config.yaml: %v", err)
	}
}

func TestParseInvalid(t *testing.T) {
	tests := []struct {
		name    string
		replace [2]string
		wantErr string
	}{
		{"unknown field", [2]string{"proxies:", "unknown: 1\nproxies:"}, "unknown"},
		{"source not /96", [2]string{"64:ff9b:1:6449:6:2001::/96", "64:ff9b:1:6449:6::/80"}, "proxy_source"},
		{"source is IPv4", [2]string{"64:ff9b:1:6449:6:2001::/96", "192.0.2.0/24"}, "proxy_source"},
		{"source has host bits", [2]string{"64:ff9b:1:6449:6:2001::/96", "64:ff9b:1:6449:6:2001::1/96"}, "proxy_source"},
		{"IPv6 listen address", [2]string{"[192.0.2.100]", "[2001:db8::100]"}, "listen"},
		{"no listen address", [2]string{"listen: [192.0.2.100]", "listen: []"}, "listen"},
		{"no ports", [2]string{"tls: [465, 993]", "tls: []"}, "port"},
		{"port zero", [2]string{"tls: [443]", "tls: [0]"}, "port"},
		{"UDP port zero", [2]string{"udp: [443]", "udp: [0]"}, "port"},
		{"duplicate UDP port", [2]string{"udp: [443]", "udp: [443, 443]"}, "twice"},
		{"HTTP port zero", [2]string{"http: [80]", "http: [0]"}, "port"},
		{"same port for TLS and HTTP", [2]string{"http: [80]", "http: [443]"}, "twice"},
		{"no backends", [2]string{"      - 2001:db8:aaaa:25::/64\n", ""}, "backends"},
		{"IPv4 backend", [2]string{"2001:db8:aaaa:25::/64", "192.0.2.0/24"}, "backends"},
		{"backend has host bits", [2]string{"2001:db8:aaaa:25::/64", "2001:db8:aaaa:25::1/64"}, "backends"},
		{"duplicate name", [2]string{"name: mail", "name: web"}, "name"},
		{"missing name", [2]string{"name: mail", "name: \"\""}, "name"},
		{"bad hostname", [2]string{"- mail.example.com", "- mail..example.com"}, "hostname"},
		{"wildcard in middle", [2]string{`"*.mail.example.com"`, `"mail.*.example.com"`}, "hostname"},
		{"bad default hostname", [2]string{"default_hostname: mail.example.com", "default_hostname: -bad"}, "default_hostname"},
		{"uppercase hostname", [2]string{"- mail.example.com", "- Mail.example.com"}, "lowercase"},
		{"trailing dot hostname", [2]string{"- mail.example.com", "- mail.example.com."}, "hostnames"},
		{"empty listen address", [2]string{"[192.0.2.100]", `[""]`}, "listen"},
		{"null backend", [2]string{"      - 2001:db8:aaaa:25::/64", "      - ~"}, "backends"},
		{"backend ::/0", [2]string{"2001:db8:aaaa:25::/64", "::/0"}, "::/0"},
		{"unquoted resolver", [2]string{`"[2001:db8::53]:53"`, "[2001:db8::53]:53"}, "decoding"},
		{"duplicate port in one proxy", [2]string{"tls: [465, 993]", "tls: [993, 993]"}, "twice"},
		{"negative limit", [2]string{"proxies:", "limits:\n  max_connections: -1\nproxies:"}, "negative"},
		{"no tun", [2]string{"tun: siit0", "tun: \"\""}, "tun"},
		{"tun name too long", [2]string{"tun: siit0", "tun: siit0123456789ab"}, "tun"},
		{"SIIT prefix not /96", [2]string{"64:ff9b:1:6449:6:1000::/96", "64:ff9b:1:6449:6::/80"}, "prefix"},
		{"SIIT prefix overlaps proxy_source", [2]string{"64:ff9b:1:6449:6:1000::/96", "64:ff9b:1:6449:6:2001::/96"}, "proxy_source"},
		{"router is IPv6", [2]string{"router: 198.51.100.1", "router: 2001:db8::1"}, "router"},
		{"router inside a mapping", [2]string{"router: 198.51.100.1", "router: 198.51.100.130"}, "router"},
		{"MTU below 1280", [2]string{"max_pps: 1000", "max_pps: 1000\n  mtu: 1000"}, "MTU"},
		{"mapping to a smaller IPv6 prefix", [2]string{"2001:db8:bbbb:64::/124", "2001:db8:bbbb:64::/126"}, "mappings"},
		{"negative max_pps", [2]string{"max_pps: 1000", "max_pps: -1"}, "max_pps"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := strings.Replace(validConfig, test.replace[0], test.replace[1], 1)
			if data == validConfig {
				t.Fatalf("replacement %q did not change the config", test.replace[0])
			}

			_, err := Parse([]byte(data))
			if err == nil {
				t.Fatal("Parse succeeded, want an error")
			}
			if !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("error %q does not mention %q", err, test.wantErr)
			}
		})
	}
}

func TestParseDuplicateListenPort(t *testing.T) {
	data := strings.Replace(validConfig, "listen: [192.0.2.101]\n    tls: [465, 993]", "listen: [192.0.2.100]\n    tls: [443, 993]", 1)

	_, err := Parse([]byte(data))
	if err == nil || !strings.Contains(err.Error(), "192.0.2.100:443") {
		t.Fatalf("err = %v, want a duplicate 192.0.2.100:443 error", err)
	}
}

func TestParseDuplicateQUICListenPort(t *testing.T) {
	data := strings.Replace(validConfig, "listen: [192.0.2.101]\n    tls: [465, 993]", "listen: [192.0.2.100]\n    tls: [993]\n    udp: [443]", 1)

	_, err := Parse([]byte(data))
	if err == nil || !strings.Contains(err.Error(), "192.0.2.100:443") {
		t.Fatalf("err = %v, want a duplicate 192.0.2.100:443 error", err)
	}
}

func TestListeners(t *testing.T) {
	proxy := Proxy{
		Listen:   []netip.Addr{netip.MustParseAddr("192.0.2.100"), netip.MustParseAddr("192.0.2.101")},
		TLSPorts: []uint16{443, 993},
		UDPPorts: []uint16{443},
	}

	if got := proxy.TLSListeners(); len(got) != 4 || got[1] != netip.MustParseAddrPort("192.0.2.100:993") {
		t.Errorf("TLSListeners = %v", got)
	}

	if got := proxy.UDPListeners(); len(got) != 2 || got[1] != netip.MustParseAddrPort("192.0.2.101:443") {
		t.Errorf("UDPListeners = %v", got)
	}
}

func TestParseProxySourceWithoutProxies(t *testing.T) {
	_, err := Parse([]byte("proxy_source: 64:ff9b:1:6449:6::/80\n"))

	if err == nil || !strings.Contains(err.Error(), "proxy_source") {
		t.Fatalf("err = %v, want an invalid proxy_source error", err)
	}
}

func TestParseNoProxySourceWithProxies(t *testing.T) {
	data := strings.Replace(validConfig, "proxy_source: 64:ff9b:1:6449:6:2001::/96", "", 1)

	_, err := Parse([]byte(data))
	if err == nil || !strings.Contains(err.Error(), "proxy_source") {
		t.Fatalf("err = %v, want a missing proxy_source error", err)
	}
}
