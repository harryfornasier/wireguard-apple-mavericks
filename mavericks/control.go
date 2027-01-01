// SPDX-License-Identifier: MIT

package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// The control service lets the preference pane and the menu bar item switch the
// tunnel without a password. It serves root and the one user who installed it.
// It deliberately cannot change the profile: that needs an administrator.

const (
	controlLabel = "org.wireguard.mavericks.control"
	controlPlist = "/Library/LaunchDaemons/" + controlLabel + ".plist"
	controlSock  = "/var/run/wg-mavericks.sock"
	ownerPath    = installTo + "/owner"
	paneDir      = "/Library/PreferencePanes/WireGuard.prefPane"
	menuName     = "WireGuard Menu.app"
	menuApp      = installTo + "/" + menuName
	menuLabel    = "org.wireguard.mavericks.menu"
	menuAgent    = "/Library/LaunchAgents/" + menuLabel + ".plist"
)

// Info is the reply to every request.
type Info struct {
	Version   string   `json:"version"`
	Error     string   `json:"error,omitempty"`
	Installed bool     `json:"installed"`
	On        bool     `json:"on"`
	Server    string   `json:"server,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	DNS       []string `json:"dns,omitempty"`
	Full      bool     `json:"full"`
	AllowLAN  bool     `json:"allow_lan"`
	Interface string   `json:"interface,omitempty"`
	// Seconds since the server last answered; -1 if it has not yet.
	HandshakeAge int64  `json:"handshake_age"`
	RX           uint64 `json:"rx"`
	TX           uint64 `json:"tx"`
}

type controller struct {
	mu       sync.Mutex // one change at a time
	info     func() Info
	up, down func() error
	setLAN   func(bool) error
}

func (c *controller) handle(request string) Info {
	var err error
	if request != "status" {
		c.mu.Lock()
		defer c.mu.Unlock()
	}
	switch request {
	case "status":
	case "up":
		err = c.up()
	case "down":
		err = c.down()
	case "lan on", "lan off":
		err = c.setLAN(request == "lan on")
	default:
		err = errors.New("unknown request")
	}
	i := c.info()
	if err != nil {
		i.Error = err.Error()
	}
	return i
}

func (c *controller) serve(l net.Listener, allowed func(net.Conn) bool) error {
	for {
		conn, err := l.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer conn.Close()
			if !allowed(conn) {
				_, _ = io.WriteString(conn, `{"error":"This user may not control WireGuard.","denied":true}`+"\n")
				return
			}
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			line, err := bufio.NewReader(io.LimitReader(conn, 64)).ReadString('\n')
			if err != nil {
				return
			}
			_ = conn.SetDeadline(time.Now().Add(90 * time.Second))
			_ = json.NewEncoder(conn).Encode(c.handle(strings.TrimSpace(line)))
		}()
	}
}

func currentInfo() Info {
	i := Info{Version: version, HandshakeAge: -1}
	job, err := os.ReadFile(plistPath)
	if err != nil {
		return i
	}
	_, c, err := readConfig(confPath)
	if err != nil {
		i.Error = "The installed profile cannot be read: " + err.Error()
		return i
	}
	i.Installed = true
	i.AllowLAN = strings.Contains(string(job), "--allow-lan")
	i.Server = net.JoinHostPort(c.EndpointHost, strconv.Itoa(int(c.EndpointPort)))
	i.Full = c.FullTunnel()
	for _, a := range c.Addresses {
		i.Addresses = append(i.Addresses, a.Addr().String())
	}
	for _, a := range c.DNS {
		i.DNS = append(i.DNS, a.String())
	}
	if s, err := queryStatus(); err == nil {
		i.On, i.Interface, i.RX, i.TX = true, s.name, s.rx, s.tx
		if !s.handshake.IsZero() {
			i.HandshakeAge = max(0, int64(time.Since(s.handshake)/time.Second))
		}
	} else {
		i.On = loaded() // starting, or failing and being retried
	}
	return i
}

func setLAN(on bool) error {
	if _, err := os.Stat(plistPath); err != nil {
		return errors.New("no profile is installed")
	}
	return restart(func() error { return writeFile(plistPath, []byte(plist(on)), 0o644) })
}

// cmdControl is the launchd job behind the pane and the menu.
func cmdControl([]string) error {
	b, err := os.ReadFile(ownerPath)
	if err != nil {
		return err
	}
	owner, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 32)
	if err != nil {
		return fmt.Errorf("%s is damaged", ownerPath)
	}
	if fi, err := os.Lstat(controlSock); err == nil {
		if fi.Mode()&os.ModeSocket == 0 {
			return fmt.Errorf("%s is in the way", controlSock)
		}
		if err := os.Remove(controlSock); err != nil {
			return err
		}
	}
	l, err := net.Listen("unix", controlSock)
	if err != nil {
		return err
	}
	// Anyone may connect; who it is gets checked for every connection.
	if err := os.Chmod(controlSock, 0o666); err != nil {
		return err
	}
	c := &controller{info: currentInfo, up: bringUp, down: bringDown, setLAN: setLAN}
	return c.serve(l, func(conn net.Conn) bool {
		uid, err := peerUID(conn.(*net.UnixConn))
		return err == nil && (uid == 0 || uid == uint32(owner))
	})
}

func controlJob() string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + controlLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + binPath + `</string>
		<string>control</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>StandardErrorPath</key>
	<string>` + logPath + `</string>
</dict>
</plist>
`
}

func menuJob() string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + menuLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + menuApp + `/Contents/MacOS/WireGuard Menu</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>LimitLoadToSessionType</key>
	<string>Aqua</string>
</dict>
</plist>
`
}

// installMenu copies the menu bar item from beside this program, where the
// preference pane keeps it. The user's session starts it, not root.
func installMenu() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	src := filepath.Join(filepath.Dir(self), menuName)
	if _, err := os.Stat(src); err != nil || src == menuApp {
		return nil
	}
	for _, c := range [][]string{
		{"/bin/rm", "-rf", menuApp},
		{"/usr/bin/ditto", "--noqtn", src, menuApp},
		{"/usr/sbin/chown", "-R", "root:wheel", menuApp},
		{"/bin/chmod", "-R", "u=rwX,go=rX", menuApp},
	} {
		if _, err := execRunner("", c[0], c[1:]...); err != nil {
			return err
		}
	}
	dir := filepath.Dir(menuAgent)
	if err := os.Mkdir(dir, 0o755); err == nil {
		err = os.Chmod(dir, 0o755) // undo the umask
		if err != nil {
			return err
		}
	} else if !os.IsExist(err) {
		return err
	}
	if err := requireSafeDir(dir); err != nil {
		return err
	}
	return writeFile(menuAgent, []byte(menuJob()), 0o644)
}

// cmdEnableUI installs the program, the menu bar item and the control service
// for one user. A running tunnel is not interrupted.
func cmdEnableUI(args []string) error {
	if len(args) != 1 {
		return errors.New("expected a user ID")
	}
	uid, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil || uid == 0 {
		return errors.New("run this from the account that will use WireGuard, with sudo")
	}
	// osascript may leave the real user ID alone, and launchctl goes by that.
	if err := syscall.Setuid(0); err != nil {
		return err
	}
	if err := installProgram(); err != nil {
		return err
	}
	if err := installMenu(); err != nil {
		return err
	}
	if err := prepareLog(int(uid)); err != nil {
		return err
	}
	if err := writeFile(ownerPath, []byte(strconv.FormatUint(uid, 10)+"\n"), 0o644); err != nil {
		return err
	}
	_, _ = execRunner("", launchctl, "unload", controlPlist) // an older version
	if err := writeFile(controlPlist, []byte(controlJob()), 0o644); err != nil {
		return err
	}
	if _, err := execRunner("", launchctl, "load", "-w", controlPlist); err != nil {
		return err
	}
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if c, err := net.Dial("unix", controlSock); err == nil {
			c.Close()
			return nil
		}
	}
	return fmt.Errorf("the control service did not start; see %s", logPath)
}

// cmdImport replaces the profile, reconnecting if the tunnel was on.
func cmdImport(args []string) error {
	path, lan, err := profileArgs("import", args)
	if err != nil {
		return err
	}
	if err := syscall.Setuid(0); err != nil {
		return err
	}
	text, _, err := readConfig(path) // refuse a bad profile before disconnecting
	if err != nil {
		return err
	}
	return restart(func() error { return installProfile(text, lan) })
}

func removeUI() error {
	if _, err := os.Stat(controlPlist); err == nil {
		_, _ = execRunner("", launchctl, "unload", "-w", controlPlist)
	}
	for _, p := range []string{controlPlist, menuAgent, controlSock, ownerPath} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	// The menu bar item quits by itself once its bundle is gone. This is not
	// os.RemoveAll, which needs functions newer than 10.9.
	for _, p := range []string{menuApp, paneDir} {
		if err := requireSafeDir(filepath.Dir(p)); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return err
		}
		if _, err := execRunner("", "/bin/rm", "-rf", p); err != nil {
			return err
		}
	}
	return nil
}
