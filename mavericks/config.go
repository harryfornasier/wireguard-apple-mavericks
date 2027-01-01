// SPDX-License-Identifier: MIT

package main

import (
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// Config is a WireGuard profile with exactly one peer.
type Config struct {
	PrivateKey   string // hex
	Addresses    []netip.Prefix
	DNS          []netip.Addr
	Search       []string
	MTU          int
	ListenPort   int
	PublicKey    string // hex
	PresharedKey string // hex, may be empty
	AllowedIPs   []netip.Prefix
	EndpointHost string
	EndpointPort uint16
	Keepalive    int
}

func parseKey(s string) (string, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 32 {
		return "", errors.New("is not a WireGuard key (44 characters of base64)")
	}
	return hex.EncodeToString(b), nil
}

// parsePrefix accepts "addr" as well as "addr/bits". Host bits are kept.
func parsePrefix(s string) (netip.Prefix, error) {
	if !strings.Contains(s, "/") {
		a, err := netip.ParseAddr(s)
		if err != nil || a.Zone() != "" {
			return netip.Prefix{}, errors.New("has something that is not an IP address")
		}
		return netip.PrefixFrom(a, a.BitLen()), nil
	}
	p, err := netip.ParsePrefix(s)
	if err != nil {
		return netip.Prefix{}, errors.New("has something that is not an IP range")
	}
	return p, nil
}

func parsePrefixes(s string) (out []netip.Prefix, err error) {
	for _, f := range splitList(s) {
		p, err := parsePrefix(f)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

func splitList(s string) (out []string) {
	for _, f := range strings.Split(s, ",") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func parseInt(s string, lo, hi int) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < lo || n > hi {
		return 0, fmt.Errorf("must be a number from %d to %d", lo, hi)
	}
	return n, nil
}

// validDomain keeps names safe to hand to scutil.
func validDomain(s string) bool {
	if s == "" || len(s) > 253 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_') {
			return false
		}
	}
	return s[0] != '-' && s[0] != '.'
}

// ParseConfig reads a wg-quick style profile. Errors never contain key material.
func ParseConfig(text string) (*Config, error) {
	c := &Config{}
	section := ""
	interfaces, peers := 0, 0
	for i, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		if j := strings.IndexByte(line, '#'); j >= 0 {
			line = line[:j]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fail := func(f string, a ...any) error {
			return fmt.Errorf("line %d: %s", i+1, fmt.Sprintf(f, a...))
		}
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(line)
			switch section {
			case "[interface]":
				interfaces++
			case "[peer]":
				peers++
			default:
				return nil, fail("unknown section")
			}
			if interfaces > 1 || peers > 1 {
				return nil, fail("only one [Interface] and one [Peer] are supported")
			}
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok || section == "" {
			return nil, fail("expected \"Key = Value\" inside a section")
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		var err error
		switch section + strings.ToLower(key) {
		case "[interface]privatekey":
			c.PrivateKey, err = parseKey(val)
		case "[interface]address":
			var p []netip.Prefix
			p, err = parsePrefixes(val)
			c.Addresses = append(c.Addresses, p...)
		case "[interface]dns":
			for _, f := range splitList(val) {
				if a, e := netip.ParseAddr(f); e == nil && a.Zone() == "" {
					c.DNS = append(c.DNS, a)
				} else if validDomain(f) {
					c.Search = append(c.Search, f)
				} else {
					err = errors.New("must list IP addresses or search domains")
				}
			}
		case "[interface]mtu":
			c.MTU, err = parseInt(val, 576, 9000)
		case "[interface]listenport":
			c.ListenPort, err = parseInt(val, 0, 65535)
		case "[interface]saveconfig":
			// Meaningless here: the profile is never rewritten.
		case "[peer]publickey":
			c.PublicKey, err = parseKey(val)
		case "[peer]presharedkey":
			if val != "" {
				c.PresharedKey, err = parseKey(val)
			}
		case "[peer]allowedips":
			var p []netip.Prefix
			p, err = parsePrefixes(val)
			for _, x := range p {
				c.AllowedIPs = append(c.AllowedIPs, x.Masked())
			}
		case "[peer]endpoint":
			c.EndpointHost, c.EndpointPort, err = parseEndpoint(val)
		case "[peer]persistentkeepalive":
			if !strings.EqualFold(val, "off") {
				c.Keepalive, err = parseInt(val, 0, 65535)
			}
		default:
			// Silently dropping e.g. PostUp or Table could change what is protected.
			// A key that was broken over two lines can end up here as the name.
			if len(key) > 24 || !validDomain(key) {
				return nil, fail("not a setting; is a line broken in two?")
			}
			return nil, fail("%q is not supported", key)
		}
		if err != nil {
			return nil, fail("%s %v", key, err)
		}
	}
	for _, m := range []struct {
		missing bool
		name    string
	}{
		{c.PrivateKey == "", "PrivateKey"}, {len(c.Addresses) == 0, "Address"},
		{c.PublicKey == "", "PublicKey"}, {len(c.AllowedIPs) == 0, "AllowedIPs"},
		{c.EndpointHost == "", "Endpoint"},
	} {
		if m.missing {
			return nil, fmt.Errorf("the profile has no %s", m.name)
		}
	}
	if c.MTU == 0 {
		c.MTU = 1420
	}
	if c.MTU < 1280 && c.hasAddress(false) {
		return nil, errors.New("IPv6 needs an MTU of at least 1280")
	}
	return c, nil
}

func parseEndpoint(s string) (string, uint16, error) {
	host, port, err := net.SplitHostPort(s)
	if err != nil {
		return "", 0, errors.New("must be host:port")
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", 0, errors.New("has a bad port")
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if a.Zone() != "" || a.IsUnspecified() {
			return "", 0, errors.New("has an unusable address")
		}
	} else if !validDomain(host) {
		return "", 0, errors.New("has a bad host name")
	}
	return host, uint16(n), nil
}

func (c *Config) hasAddress(v4 bool) bool {
	for _, a := range c.Addresses {
		if a.Addr().Is4() == v4 {
			return true
		}
	}
	return false
}

// FullTunnel reports whether the profile claims all traffic of either family.
func (c *Config) FullTunnel() bool {
	halves := map[string]bool{}
	for _, p := range c.AllowedIPs {
		if p.Bits() == 0 {
			return true
		}
		halves[p.String()] = true
	}
	return halves["0.0.0.0/1"] && halves["128.0.0.0/1"] || halves["::/1"] && halves["8000::/1"]
}

// Routes lists what to send into the tunnel. /0 becomes two halves, so that the
// real default route stays in place and can still be read. The tunnel's own
// address is left out: UniFi lists it in AllowedIPs, but it must stay local.
func (c *Config) Routes() (out []netip.Prefix) {
	seen := map[netip.Prefix]bool{}
	add := func(p netip.Prefix) {
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	for _, p := range c.AllowedIPs {
		if !c.hasAddress(p.Addr().Is4()) {
			continue // no source address of that family
		}
		own := false
		for _, a := range c.Addresses {
			own = own || p.IsSingleIP() && p.Addr() == a.Addr()
		}
		switch {
		case own:
		case p.Bits() == 0 && p.Addr().Is4():
			add(netip.MustParsePrefix("0.0.0.0/1"))
			add(netip.MustParsePrefix("128.0.0.0/1"))
		case p.Bits() == 0:
			add(netip.MustParsePrefix("::/1"))
			add(netip.MustParsePrefix("8000::/1"))
		default:
			add(p)
		}
	}
	return out
}

func contains(ps []netip.Prefix, a netip.Addr) bool {
	for _, p := range ps {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// UAPI renders the configuration for wireguard-go.
func (c *Config) UAPI(endpoint netip.AddrPort) string {
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\n", c.PrivateKey)
	if c.ListenPort != 0 {
		fmt.Fprintf(&b, "listen_port=%d\n", c.ListenPort)
	}
	fmt.Fprintf(&b, "replace_peers=true\npublic_key=%s\n", c.PublicKey)
	if c.PresharedKey != "" {
		fmt.Fprintf(&b, "preshared_key=%s\n", c.PresharedKey)
	}
	fmt.Fprintf(&b, "endpoint=%s\npersistent_keepalive_interval=%d\n", endpoint, c.Keepalive)
	for _, p := range c.AllowedIPs {
		fmt.Fprintf(&b, "allowed_ip=%s\n", p)
	}
	return b.String()
}
