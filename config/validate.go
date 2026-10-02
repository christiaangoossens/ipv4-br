package config

import (
	"fmt"
	"net/netip"
	"slices"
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
	if !prefix.IsValid() && required {
		return fmt.Errorf("missing")
	}

	if !prefix.IsValid() {
		return nil
	}

	if err := validatePrefixes([]netip.Prefix{prefix}); err != nil {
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

		for _, listener := range proxy.listeners() {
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

	if len(proxy.TLS) == 0 {
		return fmt.Errorf("needs at least one port")
	}

	if slices.Contains(proxy.TLS, 0) {
		return fmt.Errorf("port 0 is not a valid port")
	}

	if err := validateBackends(proxy.Backends); err != nil {
		return fmt.Errorf("backends: %w", err)
	}

	for _, pattern := range proxy.Hostnames {
		if err := checkHostnamePattern(pattern); err != nil {
			return fmt.Errorf("hostnames: %q %w", pattern, err)
		}
	}

	if proxy.DefaultHostname == "" {
		return nil
	}

	if err := checkHostname(proxy.DefaultHostname); err != nil {
		return fmt.Errorf("default_hostname: %q %w", proxy.DefaultHostname, err)
	}

	return nil
}

// validateBackends checks that there is at least one backend prefix and that none of them is ::/0.
func validateBackends(backends []netip.Prefix) error {
	if len(backends) == 0 {
		return fmt.Errorf("needs at least one prefix")
	}

	for _, prefix := range backends {
		if prefix.IsValid() && prefix.Bits() == 0 {
			return fmt.Errorf("%v would allow the whole internet, list your announced prefixes instead", prefix)
		}
	}

	return validatePrefixes(backends)
}

// validatePrefixes checks that every prefix is an IPv6 prefix without bits set after its length.
func validatePrefixes(prefixes []netip.Prefix) error {
	for _, prefix := range prefixes {
		if !prefix.Addr().Is6() || prefix.Addr().Is4In6() {
			return fmt.Errorf("%v is not an IPv6 prefix", prefix)
		}

		if prefix.Masked() != prefix {
			return fmt.Errorf("%v has bits set after the prefix length", prefix)
		}
	}

	return nil
}

// listeners lists every address and port this proxy listens on.
func (proxy Proxy) listeners() []netip.AddrPort {
	var listeners []netip.AddrPort

	for _, address := range proxy.Listen {
		for _, port := range proxy.TLS {
			listeners = append(listeners, netip.AddrPortFrom(address, port))
		}
	}

	return listeners
}
