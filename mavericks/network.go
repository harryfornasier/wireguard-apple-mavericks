// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	// The stock /etc/pf.conf evaluates every anchor below com.apple, so rules
	// placed here work without touching any system file.
	pfAnchor = "com.apple/000.WireGuardMavericks"
	dnsKey   = "State:/Network/Service/WireGuardMavericks/DNS"

	pfctl    = "/sbin/pfctl"
	route    = "/sbin/route"
	ifconfig = "/sbin/ifconfig"
	netstat  = "/usr/sbin/netstat"
	scutil   = "/usr/sbin/scutil"
)

// Runner runs a system tool and returns its combined output.
type Runner func(stdin, name string, args ...string) (string, error)

func execRunner(stdin, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LC_ALL=C"}
	cmd.Stdin = strings.NewReader(stdin)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("%s %s: %v: %s", name, strings.Join(args, " "), err, strings.TrimSpace(out.String()))
	}
	return out.String(), nil
}

// state is what must be undone even after a crash. It lives in /var/run, which
// is emptied at boot, just like the things it describes.
type state struct {
	PFToken   string `json:"pf_token,omitempty"`
	HostRoute string `json:"host_route,omitempty"` // endpoint address
}

// Network applies and removes the system settings of one tunnel.
type Network struct {
	run       Runner
	logf      func(string, ...any)
	statePath string
	st        state

	cfg      *Config
	allowLAN bool
	// hold reports that the tunnel is only restarting, so the firewall stays.
	hold     func() bool
	tun      string         // empty until the interface exists
	endpoint netip.AddrPort // invalid until resolved
}

func (n *Network) loadState() {
	if b, err := os.ReadFile(n.statePath); err == nil {
		_ = json.Unmarshal(b, &n.st)
	}
}

func (n *Network) saveState() error {
	b, err := json.Marshal(n.st)
	if err != nil {
		return err
	}
	return os.WriteFile(n.statePath, b, 0o600)
}

func family(a netip.Addr) string {
	if a.Is4() {
		return "-inet"
	}
	return "-inet6"
}

// firewallRules blocks everything that would leave outside the tunnel.
func (n *Network) firewallRules() string {
	var b strings.Builder
	b.WriteString("pass out quick on lo0 all no state\n")
	if n.endpoint.IsValid() {
		af := "inet"
		if n.endpoint.Addr().Is6() {
			af = "inet6"
		}
		to := fmt.Sprintf("%s proto udp from any to %s port %d", af, n.endpoint.Addr(), n.endpoint.Port())
		if n.tun != "" {
			// Encrypted packets must never loop back into the tunnel.
			fmt.Fprintf(&b, "block drop out quick on %s %s\n", n.tun, to)
		}
		fmt.Fprintf(&b, "pass out quick %s no state\n", to)
		if af == "inet6" {
			b.WriteString("pass out quick inet6 proto icmp6 all no state\n")
			b.WriteString("pass out quick inet6 proto udp from any port 546 to any port 547 no state\n")
		}
	} else {
		// The endpoint is a host name that still has to be looked up.
		b.WriteString("pass out quick proto { tcp, udp } from any to any port 53 no state\n")
	}
	if n.tun != "" {
		fmt.Fprintf(&b, "pass out quick on %s all no state\n", n.tun)
	}
	b.WriteString("pass out quick inet proto udp from any port 68 to any port 67 no state\n")
	if n.allowLAN {
		if n.endpoint.IsValid() {
			b.WriteString("block return out quick proto { tcp, udp } from any to any port 53\n")
		}
		b.WriteString("pass out quick inet from any to { 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16, 169.254.0.0/16, 224.0.0.0/4 } no state\n")
		b.WriteString("pass out quick inet6 from any to { fe80::/10, ff00::/8 } no state\n")
	}
	// The label lets ensureFirewall see whether these exact rules are loaded.
	sum := sha256.Sum256([]byte(b.String()))
	fmt.Fprintf(&b, "block return out quick all label \"wgm-%x\"\n", sum[:8])
	return b.String()
}

func labelOf(rules string) string {
	i := strings.LastIndex(rules, "wgm-")
	return rules[i : i+4+16]
}

// ensureFirewall loads the rules if they are not already in force, and checks
// that the system really evaluates them.
func (n *Network) ensureFirewall() error {
	if !n.cfg.FullTunnel() {
		return nil
	}
	rules := n.firewallRules()
	loaded, _ := n.run("", pfctl, "-a", pfAnchor, "-s", "rules")
	if !strings.Contains(loaded, labelOf(rules)) {
		if out, err := n.run(rules, pfctl, "-a", pfAnchor, "-f", "-"); err != nil {
			return fmt.Errorf("loading firewall rules: %w", err)
		} else if loaded, _ = n.run("", pfctl, "-a", pfAnchor, "-s", "rules"); !strings.Contains(loaded, labelOf(rules)) {
			return fmt.Errorf("firewall rules did not load: %s", strings.TrimSpace(out))
		}
	}
	info, _ := n.run("", pfctl, "-s", "info")
	if n.st.PFToken == "" || !strings.Contains(info, "Status: Enabled") {
		out, err := n.run("", pfctl, "-E")
		if err != nil {
			return fmt.Errorf("enabling the firewall: %w", err)
		}
		for _, line := range strings.Split(out, "\n") {
			if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == "Token" {
				n.st.PFToken = strings.TrimSpace(v)
			}
		}
		if err := n.saveState(); err != nil {
			return err
		}
	}
	root, _ := n.run("", pfctl, "-s", "rules")
	if !strings.Contains(root, `anchor "com.apple/*"`) {
		return fmt.Errorf("the main firewall ruleset does not evaluate com.apple anchors; restore the stock /etc/pf.conf and run: sudo pfctl -f /etc/pf.conf")
	}
	return nil
}

func (n *Network) configureInterface() error {
	for _, a := range n.cfg.Addresses {
		ip := a.Addr().String()
		args := []string{n.tun, "inet", ip, ip, "netmask", "255.255.255.255", "alias"}
		if a.Addr().Is6() {
			args = []string{n.tun, "inet6", ip, "prefixlen", "128", "alias"}
		}
		if _, err := n.run("", ifconfig, args...); err != nil {
			return err
		}
	}
	_, err := n.run("", ifconfig, n.tun, "up")
	return err
}

// gateway is where the default route points: an address, or just an interface.
type gateway struct{ addr, iface string }

// parseDefault finds the primary default route in `netstat -nr` output.
// Routes flagged I are scoped to one interface and do not count.
func parseDefault(out, tun string) (gateway, bool) {
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[0] != "default" || strings.Contains(f[2], "I") {
			continue
		}
		g := gateway{addr: f[1]}
		for _, name := range f[3:] { // column position differs between families
			if name[0] >= 'a' && name[0] <= 'z' {
				g.iface = name
				break
			}
		}
		if g.iface == "" || g.iface == tun {
			continue
		}
		if _, err := netip.ParseAddr(g.addr); err != nil {
			g.addr = ""
		}
		return g, true
	}
	return gateway{}, false
}

func parseRouteGet(out string) (gw, iface string) {
	for _, line := range strings.Split(out, "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(line), ":"); ok {
			switch k {
			case "gateway":
				gw = strings.TrimSpace(v)
			case "interface":
				iface = strings.TrimSpace(v)
			}
		}
	}
	return gw, iface
}

var localSubnets = func(except string) (out []netip.Prefix) {
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Name == except {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				out = append(out, p.Masked())
			}
		}
	}
	return out
}

// ensureEndpointRoute keeps encrypted packets on the real network.
func (n *Network) ensureEndpointRoute() error {
	ep := n.endpoint.Addr()
	if !contains(n.cfg.Routes(), ep) || contains(localSubnets(n.tun), ep) {
		return n.removeEndpointRoute()
	}
	table, err := n.run("", netstat, "-nr", "-f", strings.TrimPrefix(family(ep), "-"))
	if err != nil {
		return err
	}
	gw, online := parseDefault(table, n.tun)
	got, _ := n.run("", route, "-n", "get", family(ep), ep.String())
	curGW, curIf := parseRouteGet(got)
	args := []string{family(ep), ep.String()}
	switch {
	case !online: // park it, or packets would loop through the tunnel
		lo := "127.0.0.1"
		if ep.Is6() {
			lo = "::1"
		}
		if n.st.HostRoute != "" && curGW == lo {
			return nil
		}
		args = append(args, lo, "-blackhole")
	case gw.addr != "":
		if n.st.HostRoute != "" && curGW == gw.addr && curIf == gw.iface {
			return nil
		}
		args = append(args, "-gateway", gw.addr)
	default:
		if n.st.HostRoute != "" && curIf == gw.iface {
			return nil
		}
		args = append(args, "-interface", gw.iface)
	}
	_ = n.removeEndpointRoute()
	n.st.HostRoute = ep.String()
	if err := n.saveState(); err != nil {
		return err
	}
	if err := n.addRoute(args...); err != nil {
		return err
	}
	if online {
		n.logf("reaching the server through %s %s", gw.iface, gw.addr)
	} else {
		n.logf("no network; waiting for one")
	}
	return nil
}

func (n *Network) removeEndpointRoute() error {
	if n.st.HostRoute == "" {
		return nil
	}
	if a, err := netip.ParseAddr(n.st.HostRoute); err == nil {
		_, _ = n.run("", route, "-q", "-n", "delete", family(a), a.String()) // may be gone already
	}
	n.st.HostRoute = ""
	return n.saveState()
}

// probe picks an address inside p to look up. 10.9's route(8) takes an address
// whose host part is empty (0.0.0.0, 128.0.0.0, 192.168.1.0) for a network, and
// then reports that exact entry instead of where the address would go.
func probe(p netip.Prefix) netip.Addr {
	switch {
	case p.IsSingleIP():
		return p.Addr()
	case p.Bits() <= 1 && p.Addr().IsUnspecified(): // 0.0.0.1 and ::1 are special
		if p.Addr().Is4() {
			return netip.MustParseAddr("1.0.0.1")
		}
		return netip.MustParseAddr("1000::1")
	}
	return p.Addr().Next()
}

// addRoute also reads the output, because route(8) exits 0 when adding fails.
func (n *Network) addRoute(args ...string) error {
	out, err := n.run("", route, append([]string{"-q", "-n", "add"}, args...)...)
	if err == nil && strings.Contains(out, "writing to routing socket") {
		err = fmt.Errorf("route add %s: %s", strings.Join(args, " "), strings.Join(strings.Fields(out), " "))
	}
	return err
}

func (n *Network) ensureTunnelRoutes() error {
	for _, p := range n.cfg.Routes() {
		to := probe(p)
		via := func() (string, string) {
			out, _ := n.run("", route, "-n", "get", family(to), to.String())
			_, iface := parseRouteGet(out)
			return iface, out
		}
		if iface, _ := via(); iface == n.tun {
			continue
		}
		err := n.addRoute(family(p.Addr()), p.String(), "-interface", n.tun)
		if iface, out := via(); iface != n.tun {
			if n.cfg.FullTunnel() && p.Bits() == 1 {
				return fmt.Errorf("could not route %s into the tunnel: %v; %s goes to: %s", p, err, to, strings.Join(strings.Fields(out), " "))
			}
			n.logf("warning: %s stays on %q, probably because this network uses the same addresses", p, iface)
		}
	}
	return nil
}

func (n *Network) dnsScript() string {
	var servers []string
	for _, a := range n.cfg.DNS {
		servers = append(servers, a.String())
	}
	// The empty match domain matches every name, ahead of the normal resolver.
	match := `""`
	for _, d := range n.cfg.Search {
		match += " " + d
	}
	return "d.init\nd.add ServerAddresses * " + strings.Join(servers, " ") +
		"\nd.add SupplementalMatchDomains * " + match + "\nset " + dnsKey + "\nquit\n"
}

func (n *Network) ensureDNS() error {
	if len(n.cfg.DNS) == 0 {
		return nil
	}
	show := "show " + dnsKey + "\nquit\n"
	if out, _ := n.run(show, scutil); strings.Contains(out, "ServerAddresses") {
		return nil
	}
	if _, err := n.run(n.dnsScript(), scutil); err != nil {
		return err
	}
	// scutil exits 0 even when a command inside it fails.
	if out, _ := n.run(show, scutil); !strings.Contains(out, "ServerAddresses") {
		return fmt.Errorf("setting DNS failed: %s", strings.TrimSpace(out))
	}
	return nil
}

func (n *Network) removeDNS() {
	_, _ = n.run("remove "+dnsKey+"\nquit\n", scutil)
}

// Converge brings the system to the wanted state, and does nothing if it is there.
func (n *Network) Converge() error {
	for _, step := range []func() error{n.ensureFirewall, n.ensureEndpointRoute, n.ensureTunnelRoutes, n.ensureDNS} {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// Cleanup undoes everything, including what an earlier crash left behind.
func (n *Network) Cleanup() error {
	n.removeDNS()
	err := n.removeEndpointRoute()
	if n.hold != nil && n.hold() {
		return err
	}
	if e := n.removeFirewall(); e != nil {
		err = e
	}
	_ = os.Remove(n.statePath)
	return err
}

func (n *Network) removeFirewall() error {
	_, err := n.run("", pfctl, "-a", pfAnchor, "-F", "rules")
	if n.st.PFToken != "" {
		_, _ = n.run("", pfctl, "-X", n.st.PFToken)
		n.st.PFToken = ""
	}
	return err
}
