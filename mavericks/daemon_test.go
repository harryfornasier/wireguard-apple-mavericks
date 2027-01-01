// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/tun/tuntest"
)

// fakeMac imitates the five system tools closely enough to check decisions. It
// says nothing about whether the real tools accept the same arguments.
type fakeMac struct {
	sync.Mutex
	gw      string // default gateway on en0, empty when offline
	routes  map[string]string
	rules   string
	rootPF  string
	enabled bool
	dns     string
	log     []string
	failPF  bool
}

func newMac() *fakeMac {
	return &fakeMac{gw: "192.168.1.1", routes: map[string]string{}, rootPF: `anchor "com.apple/*" all`}
}

func (m *fakeMac) lookup(a netip.Addr) string {
	best, via := -1, ""
	for k, v := range m.routes {
		if p := netip.MustParsePrefix(k); p.Contains(a) && p.Bits() > best {
			best, via = p.Bits(), v
		}
	}
	if best < 0 && m.gw != "" {
		via = m.gw + " en0"
	}
	return via
}

func (m *fakeMac) run(stdin, name string, args ...string) (string, error) {
	m.Lock()
	defer m.Unlock()
	line := strings.TrimSpace(filepath.Base(name) + " " + strings.Join(args, " "))
	m.log = append(m.log, line)
	pfx := func(s string) string { p, _ := parsePrefix(s); return p.String() }
	switch {
	case name == pfctl && strings.HasSuffix(line, "-f -"):
		if m.failPF {
			return "syntax error", errors.New("exit status 1")
		}
		m.rules = stdin
	case line == "pfctl -s rules":
		return m.rootPF, nil
	case line == "pfctl -s info":
		return map[bool]string{true: "Status: Enabled", false: "Status: Disabled"}[m.enabled], nil
	case line == "pfctl -E":
		m.enabled = true
		return "pf enabled\nToken : 1234567\n", nil
	case name == pfctl && args[0] == "-X":
		m.enabled = false
	case name == pfctl && strings.HasSuffix(line, "-F rules"):
		m.rules = ""
	case name == pfctl:
		return m.rules, nil
	case name == netstat:
		out := "Internet:\nDestination Gateway Flags Refs Use Netif Expire\n"
		if m.gw != "" {
			out += "default " + m.gw + " UGSc 12 0 en0\n"
		}
		return out + "default 10.99.0.1 UGScI 0 0 en1\n", nil
	case name == route && args[1] == "get":
		// As in 10.9's route.c: an IPv4 address with an empty classful host
		// part is taken as a network and only matches that exact entry.
		a := netip.MustParseAddr(args[3])
		via := m.lookup(a)
		if bits, isNet := classfulNet(a); isNet {
			via = m.routes[netip.PrefixFrom(a, bits).String()]
			if bits == 0 && via == "" && m.gw != "" {
				via = m.gw + " en0"
			}
		}
		f := strings.Fields(via)
		if len(f) == 0 {
			return "not in table", errors.New("exit status 1")
		}
		return fmt.Sprintf("    gateway: %s\n  interface: %s\n", f[0], f[1]), nil
	case name == route && args[2] == "add":
		if _, ok := m.routes[pfx(args[4])]; ok {
			return "route: writing to routing socket: File exists\nadd net: File exists\n", nil // really exits 0
		}
		switch {
		case args[5] == "-interface":
			m.routes[pfx(args[4])] = "link " + args[6]
		case args[5] == "-gateway":
			m.routes[pfx(args[4])] = args[6] + " en0"
		default:
			m.routes[pfx(args[4])] = args[5] + " lo0"
		}
	case name == route:
		delete(m.routes, pfx(args[4]))
	case name == scutil && strings.HasPrefix(stdin, "show"):
		if m.dns == "" {
			return "No such key", nil
		}
		return m.dns, nil
	case name == scutil && strings.HasPrefix(stdin, "remove"):
		m.dns = ""
	case name == scutil:
		m.dns = stdin
	}
	return "", nil
}

func classfulNet(a netip.Addr) (bits int, isNet bool) {
	if !a.Is4() {
		return 0, false
	}
	b := a.As4()
	switch {
	case b == [4]byte{}:
		return 0, true
	case b[0] < 128:
		return 8, b[1] == 0 && b[2] == 0 && b[3] == 0
	case b[0] < 192:
		return 16, b[2] == 0 && b[3] == 0
	}
	return 24, b[3] == 0
}

func newNet(t *testing.T, m *fakeMac, c *Config) *Network {
	old := localSubnets
	localSubnets = func(string) []netip.Prefix { return nil }
	t.Cleanup(func() { localSubnets = old })
	return &Network{run: m.run, logf: t.Logf, statePath: filepath.Join(t.TempDir(), "state"), cfg: c}
}

func TestFollowsNetworkChanges(t *testing.T) {
	m := newMac()
	n := newNet(t, m, mustParse(t, unifi))
	n.tun, n.endpoint = "utun3", netip.MustParseAddrPort("203.0.113.9:51820")
	step := func(want string) {
		t.Helper()
		if err := n.Converge(); err != nil {
			t.Fatal(err)
		}
		if got := m.routes["203.0.113.9/32"]; got != want {
			t.Fatalf("endpoint via %q, want %q", got, want)
		}
		if m.lookup(netip.MustParseAddr("8.8.8.8")) != "link utun3" {
			t.Fatal("ordinary traffic is not tunnelled")
		}
		// A second pass must change nothing, or change events would loop.
		m.log = nil
		if err := n.Converge(); err != nil {
			t.Fatal(err)
		}
		for _, l := range m.log {
			if regexp.MustCompile(` add | delete | -f -| -E`).MatchString(l) {
				t.Errorf("not idempotent: %s", l)
			}
		}
	}
	step("192.168.1.1 en0")
	m.gw = "10.0.0.1"
	step("10.0.0.1 en0")
	m.gw = ""
	step("127.0.0.1 lo0")
	m.gw = "10.0.0.1"
	step("10.0.0.1 en0")

	// Someone else resets the firewall and DNS.
	m.rules, m.dns, m.enabled = "", "", false
	if err := n.Converge(); err != nil || m.rules == "" || m.dns == "" || !m.enabled {
		t.Fatalf("not repaired: %v", err)
	}
	if !strings.Contains(m.dns, `SupplementalMatchDomains * ""`) {
		t.Error("DNS does not match every name")
	}

	// A new process must be able to clean up after a crash.
	again := newNet(t, m, nil)
	again.statePath = n.statePath
	again.loadState()
	if err := again.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if m.rules != "" || m.dns != "" || m.enabled || m.routes["203.0.113.9/32"] != "" {
		t.Errorf("left behind: %+v", m)
	}
}

func TestFirewallRules(t *testing.T) {
	n := newNet(t, newMac(), mustParse(t, unifi))
	boot := n.firewallRules()
	if !strings.Contains(boot, "port 53 no state") || strings.Contains(boot, "utun") {
		t.Errorf("while resolving:\n%s", boot)
	}
	n.tun, n.endpoint = "utun3", netip.MustParseAddrPort("203.0.113.9:51820")
	up := n.firewallRules()
	if strings.Contains(up, "port 53") || strings.Contains(up, "192.168.0.0/16") {
		t.Errorf("too open:\n%s", up)
	}
	if strings.Index(up, "block drop out quick on utun3") > strings.Index(up, "pass out quick on utun3") {
		t.Error("loop protection comes too late")
	}
	lines := strings.Split(strings.TrimSpace(up), "\n")
	if !strings.HasPrefix(lines[len(lines)-1], "block return out quick all label") {
		t.Error("does not end by blocking everything")
	}
	n.allowLAN = true
	lan := n.firewallRules()
	if i := strings.Index(lan, "to any port 53\n"); i < 0 || i > strings.Index(lan, "192.168.0.0/16") {
		t.Errorf("LAN DNS is not blocked first:\n%s", lan)
	}
}

func TestFirewallMustWork(t *testing.T) {
	for name, breakIt := range map[string]func(*fakeMac){
		"rejected rules":  func(m *fakeMac) { m.failPF = true },
		"foreign pf.conf": func(m *fakeMac) { m.rootPF = "pass all" },
	} {
		m := newMac()
		breakIt(m)
		c := mustParse(t, unifi)
		n := newNet(t, m, c)
		d := &Daemon{net: n, cfg: c, log: device.NewLogger(device.LogLevelSilent, ""), openTun: func(int) (tun.Device, error) {
			t.Errorf("%s: went on without a firewall", name)
			return nil, errors.New("stop")
		}}
		if err := d.Run(context.Background()); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func key(t *testing.T) (priv, pub []byte) {
	k, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k.Bytes(), k.PublicKey().Bytes()
}

// The daemon against an independent wireguard-go peer, over real UDP.
func TestTunnelEndToEnd(t *testing.T) {
	sPriv, sPub := key(t)
	cPriv, cPub := key(t)
	psk := make([]byte, 32)
	rand.Read(psk)
	// Port 0 would not do: where IPv6 is missing, wireguard-go reports no port.
	free, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(free.LocalAddr().String())
	free.Close()
	srvTun := tuntest.NewChannelTUN()
	srv := device.NewDevice(srvTun.TUN(), conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	defer srv.Close()
	if err := srv.IpcSet(fmt.Sprintf("private_key=%x\nlisten_port=%s\npublic_key=%x\npreshared_key=%x\nallowed_ip=192.168.3.2/32\n", sPriv, port, cPub, psk)); err != nil {
		t.Fatal(err)
	}
	if err := srv.Up(); err != nil {
		t.Fatal(err)
	}
	b := base64.StdEncoding.EncodeToString
	c := mustParse(t, strings.NewReplacer(keyA, b(cPriv), keyB, b(sPub)+"\r\nPresharedKey = "+b(psk), "203.0.113.9:51820", "vpn.example.net:"+port).Replace(unifi))

	m := newMac()
	n := newNet(t, m, c)
	cliTun := tuntest.NewChannelTUN()
	lookups := 0
	changes := make(chan struct{}, 1)
	d := &Daemon{
		net: n, cfg: c, log: device.NewLogger(device.LogLevelSilent, ""),
		openTun: func(int) (tun.Device, error) { return cliTun.TUN(), nil },
		watch:   func(context.Context) <-chan struct{} { return changes },
		resolve: func(context.Context, string) ([]netip.Addr, error) {
			if lookups++; lookups == 1 {
				if m.rules == "" {
					t.Error("lookup before the firewall was up")
				}
				return nil, errors.New("no network yet")
			}
			return []netip.Addr{netip.MustParseAddr("::1"), netip.MustParseAddr("127.0.0.1")}, nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx) }()

	pass := func(from, to *tuntest.ChannelTUN, dst, src string) {
		t.Helper()
		p := tuntest.Ping(netip.MustParseAddr(dst), netip.MustParseAddr(src))
		limit := time.After(15 * time.Second)
		select {
		case from.Outbound <- p:
		case err := <-done:
			t.Fatal("daemon stopped: ", err)
		case <-limit:
			t.Fatal("not sent")
		}
		select {
		case got := <-to.Inbound:
			if !bytes.Equal(got, p) {
				t.Fatal("packet was altered")
			}
		case <-limit:
			t.Fatal("not received")
		}
	}
	pass(cliTun, srvTun, "192.168.3.1", "192.168.3.2")
	pass(srvTun, cliTun, "192.168.3.2", "8.8.8.8")
	m.Lock()
	if !strings.Contains(m.rules, "127.0.0.1 port "+port) || m.dns == "" {
		t.Errorf("system not configured: %s", m.rules)
	}
	m.Unlock()
	cancel()
	changes <- struct{}{}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
	if m.rules != "" || m.dns != "" || m.enabled || m.routes["127.0.0.1/32"] != "" {
		t.Errorf("left behind: rules %q dns %q routes %v", m.rules, m.dns, m.routes)
	}
}

func TestProbe(t *testing.T) {
	for p, want := range map[string]string{
		"0.0.0.0/1": "1.0.0.1", "128.0.0.0/1": "128.0.0.1", "192.168.1.0/24": "192.168.1.1",
		"192.168.3.1/32": "192.168.3.1", "::/1": "1000::1", "8000::/1": "8000::1",
	} {
		got := probe(netip.MustParsePrefix(p))
		if _, isNet := classfulNet(got); got.String() != want || isNet {
			t.Errorf("%s: probe %s, want %s", p, got, want)
		}
	}
}

func TestRouteFailureIsReported(t *testing.T) {
	m := newMac()
	m.routes["0.0.0.0/1"] = "10.9.9.9 en1" // e.g. another VPN
	n := newNet(t, m, mustParse(t, unifi))
	n.tun, n.endpoint = "utun3", netip.MustParseAddrPort("203.0.113.9:51820")
	if err := n.Converge(); err == nil || !strings.Contains(err.Error(), "File exists") {
		t.Errorf("got %v", err)
	}
}
