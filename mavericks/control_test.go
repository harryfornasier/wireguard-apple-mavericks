// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestControl(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	on, lan := false, false // changed and read by one request at a time
	var allow atomic.Bool
	allow.Store(true)
	c := &controller{
		info:   func() Info { return Info{Installed: true, On: on, AllowLAN: lan, HandshakeAge: -1} },
		up:     func() error { on = true; return nil },
		down:   func() error { return errors.New("stuck") },
		setLAN: func(b bool) error { lan = b; return nil },
	}
	go c.serve(l, func(net.Conn) bool { return allow.Load() })
	ask := func(q string) (i Info) {
		t.Helper()
		conn, err := net.Dial("unix", sock)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		io.WriteString(conn, q+"\n")
		b, err := bufio.NewReader(conn).ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(b, &i); err != nil {
			t.Fatal(err)
		}
		return i
	}
	if i := ask("status"); i.On || !i.Installed || i.Error != "" {
		t.Errorf("status: %+v", i)
	}
	if i := ask("up"); !i.On {
		t.Errorf("up: %+v", i)
	}
	if i := ask("down"); i.Error != "stuck" {
		t.Errorf("down: %+v", i)
	}
	if i := ask("lan on"); !i.AllowLAN {
		t.Errorf("lan: %+v", i)
	}
	if i := ask("import /tmp/x"); !strings.Contains(i.Error, "unknown") {
		t.Errorf("import must not be possible here: %+v", i)
	}
	allow.Store(false)
	if i := ask("lan off"); i.Error == "" || i.Installed {
		t.Errorf("a stranger was served: %+v", i)
	}
}
