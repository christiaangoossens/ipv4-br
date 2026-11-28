// Package config loads and validates the ipv4-br configuration file.
package config

import (
	"bytes"
	"fmt"
	"net/netip"
	"os"

	"go.yaml.in/yaml/v3"
)

// Defaults for the optional limits.
const (
	DefaultMaxConnections = 10000
	DefaultMaxPerClient   = 1000
)

// Config is the whole configuration file.
type Config struct {
	// Resolver is the DNS server for backend lookups. The zero value means the system resolver.
	Resolver netip.AddrPort `yaml:"resolver"`

	// ProxySource is the /96 that embeds client IPv4 addresses. It is unique per host running the proxy.
	ProxySource netip.Prefix `yaml:"proxy_source"`

	// Proxies are the name-based proxies to run.
	Proxies []Proxy `yaml:"proxies"`

	// Limits caps the connections over all proxies, for TCP and UDP separately.
	Limits Limits `yaml:"limits"`

	// SIIT optionally runs a stateless translator that gives servers their own IPv4 addresses.
	SIIT *SIIT `yaml:"siit"`
}

// Proxy is one name-based proxy: a set of listen addresses and ports with the backends they may reach.
type Proxy struct {
	Name   string       `yaml:"name"`
	Listen []netip.Addr `yaml:"listen"`

	// TLSPorts are TCP ports for TLS.
	TLSPorts []uint16 `yaml:"tls"`

	// HTTPPorts are TCP ports for plain HTTP, routed by the Host header.
	HTTPPorts []uint16 `yaml:"http"`

	// UDPPorts are UDP ports for QUIC and DTLS, which the proxy tells apart by their first packet.
	UDPPorts []uint16 `yaml:"udp"`

	// Backends must resolve into one of these prefixes.
	Backends []netip.Prefix `yaml:"backends"`

	// Hostnames optionally restricts the accepted names: exact names or "*.example.com" patterns.
	Hostnames []string `yaml:"hostnames"`

	// DefaultHostname is used for clients that send no server name.
	DefaultHostname string `yaml:"default_hostname"`
}

// Limits caps the resources clients can take.
type Limits struct {
	MaxConnections int `yaml:"max_connections"`
	MaxPerClient   int `yaml:"max_per_client"`
}

// Load reads and validates the configuration file at path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	return Parse(data)
}

// Parse decodes and validates a configuration. Unknown fields are an error, so typos never pass silently.
func Parse(data []byte) (*Config, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	var cfg Config
	if err := decoder.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("decoding config: %w", err)
	}

	cfg.applyDefaults()

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return &cfg, nil
}

// TLSListeners lists every TCP address and port this proxy listens on for TLS.
func (proxy Proxy) TLSListeners() []netip.AddrPort {
	return proxy.listeners(proxy.TLSPorts)
}

// HTTPListeners lists every TCP address and port this proxy listens on for HTTP.
func (proxy Proxy) HTTPListeners() []netip.AddrPort {
	return proxy.listeners(proxy.HTTPPorts)
}

// UDPListeners lists every UDP address and port this proxy listens on, for QUIC and DTLS.
func (proxy Proxy) UDPListeners() []netip.AddrPort {
	return proxy.listeners(proxy.UDPPorts)
}

// listeners combines every listen address with every port.
func (proxy Proxy) listeners(ports []uint16) []netip.AddrPort {
	var listeners []netip.AddrPort

	for _, address := range proxy.Listen {
		for _, port := range ports {
			listeners = append(listeners, netip.AddrPortFrom(address, port))
		}
	}

	return listeners
}

// applyDefaults fills in the optional settings that were left out.
func (cfg *Config) applyDefaults() {
	if cfg.Limits.MaxConnections == 0 {
		cfg.Limits.MaxConnections = DefaultMaxConnections
	}

	if cfg.Limits.MaxPerClient == 0 {
		cfg.Limits.MaxPerClient = DefaultMaxPerClient
	}
}
