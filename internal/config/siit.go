package config

import (
	"fmt"
	"net/netip"

	"github.com/christiaangoossens/go-siit"
)

// maxTunNameLength is the longest Linux interface name (IFNAMSIZ minus the closing zero byte).
const maxTunNameLength = 15

// SIIT is the translator of an SIIT-DC Border Relay (RFC 7755).
type SIIT struct {
	// Tun is the name of an existing tun device that the translator reads and writes packets on.
	Tun string `yaml:"tun"`

	// Prefix is the IPv6 /96 that the IPv4 internet appears from. It is the same on every host.
	Prefix netip.Prefix `yaml:"prefix"`

	// Router is this host's own IPv4 address, the source of the ICMP errors the translator sends.
	Router netip.Addr `yaml:"router"`

	// MTU is the largest IPv6 packet the translator sends. Zero means 1280.
	MTU uint32 `yaml:"mtu"`

	// MaxPPS caps the packets per second over all mappings. Zero means no cap.
	MaxPPS int `yaml:"max_pps"`

	// Mappings give IPv4 addresses or prefixes to IPv6 servers (RFC 7757), such as "198.51.100.10: 2001:db8::25".
	Mappings map[string]string `yaml:"mappings"`
}

// Translator returns the configuration for the go-siit translator.
func (cfg *SIIT) Translator() (siit.Config, error) {
	translator := siit.Config{NAT64Prefix: cfg.Prefix, IPv4RouterAddress: cfg.Router, MTU: cfg.MTU}

	for ipv4, ipv6 := range cfg.Mappings {
		entry, err := siit.ParseEAMEntry(ipv4, ipv6)
		if err != nil {
			return siit.Config{}, fmt.Errorf("mappings: %w", err)
		}

		translator.EAMTable = append(translator.EAMTable, entry)
	}

	return translator, nil
}

// validate checks the translator settings. go-siit checks the mappings and the MTU, the rest is ours.
func (cfg *SIIT) validate(proxySource netip.Prefix) error {
	if cfg.Tun == "" || len(cfg.Tun) > maxTunNameLength {
		return fmt.Errorf("tun: needs a device name of 1 to %d characters", maxTunNameLength)
	}

	if err := validatePrefix(cfg.Prefix); err != nil || cfg.Prefix.Bits() != sourcePrefixBits {
		return fmt.Errorf("prefix: needs an IPv6 /96, got %v", cfg.Prefix)
	}

	if proxySource.IsValid() && cfg.Prefix.Overlaps(proxySource) {
		return fmt.Errorf("prefix: overlaps proxy_source %v", proxySource)
	}

	if !cfg.Router.Is4() {
		return fmt.Errorf("router: needs an IPv4 address, got %v", cfg.Router)
	}

	if cfg.MaxPPS < 0 {
		return fmt.Errorf("max_pps must not be negative")
	}

	translator, err := cfg.Translator()
	if err != nil {
		return err
	}

	// The router address is this host's own, so the translator must not hand it to a server.
	for _, entry := range translator.EAMTable {
		if entry.IPv4Prefix.Contains(cfg.Router) {
			return fmt.Errorf("router: %v is inside the mapping %v", cfg.Router, entry.IPv4Prefix)
		}
	}

	_, err = siit.NewTranslator(translator)

	return err
}
