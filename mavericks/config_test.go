// SPDX-License-Identifier: MIT

package main

import (
	"net/netip"
	"reflect"
	"strings"
	"testing"
)

const (
	keyA = "YAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	keyB = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="
)

// The shape of a UniFi full-tunnel client profile, including the client's own
// address inside AllowedIPs.
const unifi = "[Interface]\r\nPrivateKey = " + keyA + "\r\nAddress = 192.168.3.2/32\r\nDNS = 192.168.3.1\r\n\r\n" +
	"[Peer]\r\nPublicKey = " + keyB + "\r\nAllowedIPs = 192.168.3.1/32,192.168.3.2/32,0.0.0.0/0\r\nEndpoint = 203.0.113.9:51820\r\n"

func mustParse(t *testing.T, s string) *Config {
	t.Helper()
	c, err := ParseConfig(s)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func strs(ps []netip.Prefix) (out []string) {
	for _, p := range ps {
		out = append(out, p.String())
	}
	return
}

func TestUniFiProfile(t *testing.T) {
	c := mustParse(t, "\ufeff"+unifi)
	if !c.FullTunnel() || c.MTU != 1420 || c.EndpointHost != "203.0.113.9" || c.EndpointPort != 51820 {
		t.Fatalf("%+v", c)
	}
	want := []string{"192.168.3.1/32", "0.0.0.0/1", "128.0.0.0/1"}
	if got := strs(c.Routes()); !reflect.DeepEqual(got, want) {
		t.Fatalf("routes %v, want %v", got, want)
	}
	u := c.UAPI(netip.MustParseAddrPort("203.0.113.9:51820"))
	for _, s := range []string{"allowed_ip=0.0.0.0/0\n", "allowed_ip=192.168.3.2/32\n", "endpoint=203.0.113.9:51820\n"} {
		if !strings.Contains(u, s) {
			t.Errorf("UAPI lacks %q", s)
		}
	}
}

func TestVariants(t *testing.T) {
	split := mustParse(t, strings.Replace(unifi, "192.168.3.1/32,192.168.3.2/32,0.0.0.0/0", "192.168.1.5/24, 192.168.3.0/24", 1))
	if split.FullTunnel() || !reflect.DeepEqual(strs(split.Routes()), []string{"192.168.1.0/24", "192.168.3.0/24"}) {
		t.Errorf("split: %v", split.Routes())
	}
	halves := mustParse(t, strings.Replace(unifi, "0.0.0.0/0", "0.0.0.0/1, 128.0.0.0/1", 1))
	if !halves.FullTunnel() {
		t.Error("two halves are a full tunnel")
	}
	v6 := mustParse(t, strings.Replace(unifi, "0.0.0.0/0", "0.0.0.0/0, ::/0", 1))
	for _, r := range v6.Routes() {
		if r.Addr().Is6() {
			t.Error("IPv6 route without an IPv6 address")
		}
	}
	c := mustParse(t, strings.NewReplacer("203.0.113.9", "home.example.net", "192.168.3.1\r", "192.168.3.1, home.lan\r").Replace(unifi))
	if c.EndpointHost != "home.example.net" || !reflect.DeepEqual(c.Search, []string{"home.lan"}) {
		t.Errorf("%+v", c)
	}
}

func TestRejected(t *testing.T) {
	for name, s := range map[string]string{
		"hook":         strings.Replace(unifi, "DNS =", "PostUp = rm -rf /\nDNS =", 1),
		"two peers":    unifi + "[Peer]\nPublicKey = " + keyB + "\n",
		"short key":    strings.Replace(unifi, keyA, "abcd", 1),
		"no key":       strings.Replace(unifi, "PrivateKey = "+keyA, "", 1),
		"bad port":     strings.Replace(unifi, ":51820", ":0", 1),
		"bad dns":      strings.Replace(unifi, "DNS = 192.168.3.1", "DNS = \"x\nset y", 1),
		"bad endpoint": strings.Replace(unifi, "203.0.113.9", "a b", 1),
		"empty":        "",
	} {
		_, err := ParseConfig(s)
		if err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), keyA) {
			t.Errorf("%s: error shows the private key", name)
		}
	}
}

func TestParseStatus(t *testing.T) {
	s, err := parseStatus("utun0", strings.NewReader("private_key=00\nendpoint=1.2.3.4:5\nlast_handshake_time_sec=100\nrx_bytes=7\ntx_bytes=8\nerrno=0\n\nignored=1\n"))
	if err != nil || s.endpoint != "1.2.3.4:5" || s.handshake.Unix() != 100 || s.rx != 7 || s.tx != 8 {
		t.Fatalf("%+v %v", s, err)
	}
}
