package config

import (
	"fmt"
	"net/netip"
	"slices"

	"github.com/christiaangoossens/ipv4-br/internal/hostname"
)

// The embedded client IPv4 address takes the last 32 bits, so source prefixes are always /96.
const sourcePrefixBits = 96

// validate checks the whole configuration, after defaults are applied.
func (cfg *Config) validate() error {
	if err := validateSourcePrefix(cfg.ProxySource, len(cfg.Proxies) > 0); err != nil {
		return fmt.Errorf("proxy_source: %w", err)
	}

	if err := validateProxies(cfg.Proxies); err != nil {
		return err
	}

	if cfg.Limits.MaxConnections < 0 || cfg.Limits.MaxPerClient < 0 {
		return fmt.Errorf("limits must not be negative")
	}

	return nil
}

// validateSourcePrefix checks that prefix is an IPv6 /96. It may only be left out when it isn't required.
func validateSourcePrefix(prefix netip.Prefix, required bool) error {
	if !prefix.IsValid() {
		if required {
			return fmt.Errorf("missing")
		}

		return nil
	}

	if err := validatePrefix(prefix); err != nil {
		return err
	}

	if prefix.Bits() != sourcePrefixBits {
		return fmt.Errorf("%v must be a /96", prefix)
	}

	return nil
}

// validateProxies checks every proxy, and that names and listen addresses are not shared between them.
func validateProxies(proxies []Proxy) error {
	names := make(map[string]bool)
	listeners := make(map[netip.AddrPort]string)

	for _, proxy := range proxies {
		if proxy.Name == "" || names[proxy.Name] {
			return fmt.Errorf("proxy name %q is empty or used twice", proxy.Name)
		}

		names[proxy.Name] = true

		if err := validateProxy(proxy); err != nil {
			return fmt.Errorf("proxy %s: %w", proxy.Name, err)
		}

		for _, listener := range proxy.Listeners() {
			other, taken := listeners[listener]
			if taken && other == proxy.Name {
				return fmt.Errorf("proxy %s: %v is listed twice", proxy.Name, listener)
			}

			if taken {
				return fmt.Errorf("proxy %s: %v is already used by proxy %s", proxy.Name, listener, other)
			}

			listeners[listener] = proxy.Name
		}
	}

	return nil
}

// validateProxy checks the settings of one proxy.
func validateProxy(proxy Proxy) error {
	if len(proxy.Listen) == 0 {
		return fmt.Errorf("listen: needs at least one address")
	}

	for _, address := range proxy.Listen {
		if !address.Is4() {
			return fmt.Errorf("listen: %v is not an IPv4 address", address)
		}
	}

	if len(proxy.TLSPorts) == 0 {
		return fmt.Errorf("needs at least one port")
	}

	if slices.Contains(proxy.TLSPorts, 0) {
		return fmt.Errorf("port 0 is not a valid port")
	}

	if err := validateBackends(proxy.Backends); err != nil {
		return fmt.Errorf("backends: %w", err)
	}

	for _, pattern := range proxy.Hostnames {
		if err := hostname.CheckPattern(pattern); err != nil {
			return fmt.Errorf("hostnames: %q %w", pattern, err)
		}
	}

	if proxy.DefaultHostname == "" {
		return nil
	}

	if err := hostname.Check(proxy.DefaultHostname); err != nil {
		return fmt.Errorf("default_hostname: %q %w", proxy.DefaultHostname, err)
	}

	return nil
}

// validateBackends checks that there is at least one backend prefix, and that each is a valid prefix narrower
// than ::/0.
func validateBackends(backends []netip.Prefix) error {
	if len(backends) == 0 {
		return fmt.Errorf("needs at least one prefix")
	}

	for _, prefix := range backends {
		if err := validatePrefix(prefix); err != nil {
			return err
		}

		if prefix.Bits() == 0 {
			return fmt.Errorf("%v would allow the whole internet, list your announced prefixes instead", prefix)
		}
	}

	return nil
}

// validatePrefix checks that prefix is an IPv6 prefix without bits set after its length.
func validatePrefix(prefix netip.Prefix) error {
	if !prefix.Addr().Is6() || prefix.Addr().Is4In6() {
		return fmt.Errorf("%v is not an IPv6 prefix", prefix)
	}

	if prefix.Masked() != prefix {
		return fmt.Errorf("%v has bits set after the prefix length", prefix)
	}

	return nil
}
