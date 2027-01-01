// SPDX-License-Identifier: MIT

package main

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A profile that is cut or joined anywhere must never put a key in an error,
// because errors reach the screen and the log.
func TestErrorsHideKeys(t *testing.T) {
	secret := strings.TrimRight(keyA, "=")
	text := unifi + "PresharedKey = " + keyA + "\r\n"
	try := func(s string) {
		_, err := ParseConfig(s)
		if err == nil {
			return
		}
		for i := 0; i+12 <= len(secret); i++ {
			if strings.Contains(err.Error(), secret[i:i+12]) {
				t.Fatalf("key in error: %v", err)
			}
		}
	}
	for i := range text {
		try(text[:i] + "\n" + text[i:])
		try(text[:i] + "=" + text[i:])
		try(text[:i])
	}
	for _, k := range []string{"Address", "AllowedIPs", "DNS", "Endpoint", "MTU", "Nonsense", ""} {
		for _, sec := range []string{"[Interface]\n", "[Peer]\n", ""} {
			try(sec + k + " = " + keyA + "\n")
			try(sec + k + keyA + "\n")
		}
	}
}

// The firewall must survive a restart and be gone after a real stop.
func TestRestartKeepsFirewall(t *testing.T) {
	m := newMac()
	held := true
	n := &Network{run: m.run, logf: t.Logf, statePath: filepath.Join(t.TempDir(), "s"), cfg: mustParse(t, unifi), hold: func() bool { return held }}
	if err := n.ensureFirewall(); err != nil {
		t.Fatal(err)
	}
	if err := n.Cleanup(); err != nil || m.rules == "" || !m.enabled {
		t.Fatalf("restart opened the firewall: %v", err)
	}
	held = false
	next := &Network{run: m.run, logf: t.Logf, statePath: n.statePath, hold: n.hold}
	next.loadState()
	if err := next.Cleanup(); err != nil || m.rules != "" || m.enabled {
		t.Fatalf("still blocked after stopping: %v", err)
	}
}

func openFiles() int { d, _ := os.ReadDir("/proc/self/fd"); return len(d) }

// Serving for a long time must not pile up memory, files or goroutines.
func TestControlDoesNotLeak(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var n atomic.Int64
	c := &controller{info: func() Info { return Info{} }}
	go c.serve(l, func(net.Conn) bool { return n.Add(1)%3 != 0 })
	ask := func(i int) {
		conn, err := net.Dial("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		if i%5 == 0 {
			return // hangs up without asking
		}
		_, _ = io.WriteString(conn, "status\n")
		_, _ = io.ReadAll(conn)
	}
	measure := func() (uint64, int, int) {
		time.Sleep(300 * time.Millisecond)
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc, runtime.NumGoroutine(), openFiles()
	}
	for i := range 500 {
		ask(i)
	}
	h0, g0, f0 := measure()
	for i := range 20000 {
		ask(i)
	}
	h1, g1, f1 := measure()
	t.Logf("heap %d -> %d, goroutines %d -> %d, files %d -> %d", h0, h1, g0, g1, f0, f1)
	if g1 > g0 || f1 > f0 || h1 > h0+256<<10 {
		t.Error("something is piling up")
	}
}

func TestTrimLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	_, _ = f.Write(make([]byte, maxLog))
	trimLog(f)
	if fi, _ := f.Stat(); fi.Size() != maxLog {
		t.Error("trimmed too early")
	}
	_, _ = f.WriteString("x")
	trimLog(f)
	_, _ = f.WriteString("new\n")
	if b, _ := os.ReadFile(p); string(b) != "new\n" {
		t.Errorf("log holds %d bytes", len(b))
	}
}
