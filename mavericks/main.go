// SPDX-License-Identifier: MIT

// Command wg-mavericks runs one WireGuard profile system-wide on OS X 10.9.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.zx2c4.com/wireguard/device"
)

const (
	jobLabel  = "org.wireguard.mavericks"
	installTo = "/Library/Application Support/WireGuardMavericks"
	binPath   = installTo + "/wg-mavericks"
	confPath  = installTo + "/tunnel.conf"
	plistPath = "/Library/LaunchDaemons/" + jobLabel + ".plist"
	linkPath  = "/usr/bin/wg-mavericks"
	logPath   = "/var/log/wg-mavericks.log"
	lockPath  = "/var/run/wg-mavericks.lock"
	statePath = "/var/run/wg-mavericks.state"
	namePath  = "/var/run/wg-mavericks.name"
	holdPath  = "/var/run/wg-mavericks.hold"
	launchctl = "/bin/launchctl"
)

// version is set by build.sh.
var version = "dev"

const usage = `usage:
  wg-mavericks check <profile.conf>                     show what a profile would do
  sudo wg-mavericks install [--allow-lan] <profile.conf>
  sudo wg-mavericks up | down | status | uninstall
  wg-mavericks version
`

func main() {
	syscall.Umask(0o077)
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	cmds := map[string]func([]string) error{
		"check": cmdCheck, "install": cmdInstall, "up": cmdUp, "down": cmdDown,
		"status": cmdStatus, "uninstall": cmdUninstall, "run": cmdRun,
		"import": cmdImport, "control": cmdControl, "enable-ui": cmdEnableUI,
	}
	cmd, ok := cmds[os.Args[1]]
	if !ok {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if os.Args[1] != "check" && os.Geteuid() != 0 {
		fmt.Fprintln(os.Stderr, "wg-mavericks: this needs sudo")
		os.Exit(1)
	}
	if err := cmd(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, "wg-mavericks:", err)
		os.Exit(1)
	}
}

func profileArgs(name string, args []string) (path string, allowLAN bool, err error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.BoolVar(&allowLAN, "allow-lan", false, "keep the local network reachable while everything else is tunnelled")
	if err := fs.Parse(args); err != nil {
		return "", false, err
	}
	if fs.NArg() != 1 {
		return "", false, errors.New("expected exactly one profile (options go before it)")
	}
	return fs.Arg(0), allowLAN, nil
}

func readConfig(path string) (string, *Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", nil, err
	}
	c, err := ParseConfig(string(b))
	return string(b), c, err
}

func describe(w io.Writer, c *Config, allowLAN bool) {
	fmt.Fprintf(w, "Server:    %s port %d (UDP)\n", c.EndpointHost, c.EndpointPort)
	fmt.Fprintf(w, "Address:   %v   MTU %d\n", c.Addresses, c.MTU)
	fmt.Fprintf(w, "Tunnelled: %v\n", c.Routes())
	if len(c.DNS) > 0 {
		fmt.Fprintf(w, "DNS:       %v %s\n", c.DNS, strings.Join(c.Search, " "))
	} else {
		fmt.Fprintln(w, "DNS:       unchanged (the profile sets none)")
	}
	if c.FullTunnel() {
		lan := "including the local network"
		if allowLAN {
			lan = "except the local network"
		}
		fmt.Fprintf(w, "Firewall:  everything outside the tunnel is blocked, %s\n", lan)
	} else {
		fmt.Fprintln(w, "Firewall:  not used, because this profile only tunnels some addresses")
	}
	for _, a := range c.DNS {
		if !contains(c.Routes(), a) {
			fmt.Fprintf(w, "Warning:   DNS server %s is not inside AllowedIPs, so lookups will not use the tunnel\n", a)
		}
	}
}

func cmdCheck(args []string) error {
	path, lan, err := profileArgs("check", args)
	if err != nil {
		return err
	}
	_, c, err := readConfig(path)
	if err != nil {
		return err
	}
	describe(os.Stdout, c, lan)
	return nil
}

// requireSafeDir refuses a directory that someone other than root could swap.
func requireSafeDir(dir string) error {
	for {
		fi, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || !fi.IsDir() || st.Uid != 0 {
			return fmt.Errorf("%s must be a directory owned by root", dir)
		}
		// The admin group may write to some system folders. A sticky bit
		// stops others from replacing what root put there.
		if fi.Mode().Perm()&0o022 != 0 && fi.Mode()&os.ModeSticky == 0 {
			return fmt.Errorf("%s is writable by other users; fix its permissions first (Disk Utility: Repair Disk Permissions)", dir)
		}
		if dir == "/" {
			return nil
		}
		dir = filepath.Dir(dir)
	}
}

func writeFile(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".new"
	_ = os.Remove(tmp)
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if e := f.Chmod(mode); err == nil {
		err = e
	}
	if e := f.Chown(0, 0); err == nil {
		err = e
	}
	if e := f.Sync(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

func plist(allowLAN bool) string {
	extra := ""
	if allowLAN {
		extra = "\n\t\t<string>--allow-lan</string>"
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>` + jobLabel + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + binPath + `</string>
		<string>run</string>` + extra + `
		<string>` + confPath + `</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>10</integer>
	<key>ExitTimeOut</key>
	<integer>30</integer>
	<key>StandardOutPath</key>
	<string>` + logPath + `</string>
	<key>StandardErrorPath</key>
	<string>` + logPath + `</string>
</dict>
</plist>
`
}

func lock(wait time.Duration) (*os.File, error) {
	f, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(wait); ; time.Sleep(200 * time.Millisecond) {
		if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
			return f, nil
		}
		if time.Now().After(end) {
			f.Close()
			return nil, errors.New("the tunnel is running; run \"wg-mavericks down\" first")
		}
	}
}

func loaded() bool {
	_, err := execRunner("", launchctl, "list", jobLabel)
	return err == nil
}

// installProgram copies this program to its root-owned home.
func installProgram() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	bin, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	if err := os.Mkdir(installTo, 0o755); err != nil && !os.IsExist(err) {
		return err
	}
	if err := os.Chmod(installTo, 0o755); err != nil { // undo the umask
		return err
	}
	for _, d := range []string{installTo, filepath.Dir(plistPath)} {
		if err := requireSafeDir(d); err != nil {
			return err
		}
	}
	if err := writeFile(binPath, bin, 0o755); err != nil {
		return err
	}
	if _, err := os.Lstat(linkPath); os.IsNotExist(err) {
		if err := os.Symlink(binPath, linkPath); err != nil {
			fmt.Println("note: could not create", linkPath, "-", err)
		}
	}
	return nil
}

func installProfile(text string, allowLAN bool) error {
	if err := installProgram(); err != nil {
		return err
	}
	if err := writeFile(confPath, []byte(text), 0o600); err != nil {
		return err
	}
	if err := prepareLog(-1); err != nil {
		return err
	}
	return writeFile(plistPath, []byte(plist(allowLAN)), 0o644)
}

// prepareLog keeps the log from other accounts: it names the server and the
// networks this Mac has been on. launchd only ever appends to it.
func prepareLog(uid int) error {
	f, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	return f.Chown(uid, -1)
}

const maxLog = 2 << 20

// trimLog empties the log when it has grown too long.
func trimLog(f *os.File) {
	if fi, err := f.Stat(); err == nil && fi.Mode().IsRegular() && fi.Size() > maxLog {
		_ = f.Truncate(0)
	}
}

func holding() bool {
	_, err := os.Lstat(holdPath)
	return err == nil
}

// restart applies a change, reconnecting if the tunnel was on. The firewall
// stays in place meanwhile, so nothing gets out unprotected in between.
func restart(change func() error) error {
	if !loaded() {
		return change()
	}
	if err := writeFile(holdPath, nil, 0o600); err != nil {
		return err
	}
	err := stopTunnel()
	_ = os.Remove(holdPath)
	if err != nil {
		return err
	}
	err = change()
	if e := bringUp(); e != nil { // also after a failed change: back to how it was
		_ = bringDown() // off must mean off, not blocked
		return e
	}
	return err
}

func cmdInstall(args []string) error {
	path, lan, err := profileArgs("install", args)
	if err != nil {
		return err
	}
	text, c, err := readConfig(path)
	if err != nil {
		return err
	}
	if loaded() {
		return errors.New("the tunnel is running; run \"wg-mavericks down\" first")
	}
	if err := installProfile(text, lan); err != nil {
		return err
	}
	describe(os.Stdout, c, lan)
	fmt.Println("\nInstalled. Connect with: sudo wg-mavericks up")
	fmt.Println("The copy you installed from still holds your private key; delete it if you no longer need it.")
	return nil
}

func cmdRun(args []string) error {
	path, lan, err := profileArgs("run", args)
	if err != nil {
		return err
	}
	l, err := lock(0)
	if err != nil {
		return err
	}
	defer l.Close()
	_, c, err := readConfig(path)
	if err != nil {
		return err
	}
	stamp := func(f string, a ...any) {
		fmt.Printf("%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(f, a...))
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	n := &Network{run: execRunner, logf: stamp, statePath: statePath, cfg: c, allowLAN: lan, hold: holding}
	n.loadState()
	trimLog(os.Stdout)
	go func() {
		for range time.Tick(time.Hour) {
			trimLog(os.Stdout)
		}
	}()
	os.Setenv("WG_TUN_NAME_FILE", namePath)
	_ = os.Remove(namePath)
	defer os.Remove(namePath)
	d := &Daemon{
		net: n, cfg: c, openTun: openTun, watch: watchNetwork, uapi: true, resolve: lookup,
		log: &device.Logger{
			Verbosef: func(f string, a ...any) {
				if !strings.Contains(f, "Routine") {
					stamp(f, a...)
				}
			},
			Errorf: func(f string, a ...any) { stamp("error: "+f, a...) },
		},
	}
	return d.Run(ctx)
}

// bringUp starts the tunnel without waiting for the server.
func bringUp() error {
	if _, err := os.Stat(plistPath); err != nil {
		return errors.New("no profile is installed yet")
	}
	if loaded() {
		return nil
	}
	out, err := execRunner("", launchctl, "load", "-w", plistPath)
	if err != nil {
		return err
	}
	if !loaded() {
		return fmt.Errorf("launchd did not start the tunnel: %s", strings.TrimSpace(out))
	}
	return nil
}

func cmdUp([]string) error {
	if err := bringUp(); err != nil {
		return err
	}
	fmt.Println("Connecting...")
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		if s, err := queryStatus(); err == nil && !s.handshake.IsZero() {
			s.print(os.Stdout)
			return nil
		}
	}
	return fmt.Errorf("no answer from the server yet. It keeps trying, and a full-tunnel profile keeps all other traffic blocked until you run \"sudo wg-mavericks down\". See %s", logPath)
}

// bringDown stops the tunnel and undoes its settings, even after a crash.
func bringDown() error {
	_ = os.Remove(holdPath) // in case a restart was cut short
	return stopTunnel()
}

func stopTunnel() error {
	if loaded() {
		if _, err := execRunner("", launchctl, "unload", "-w", plistPath); err != nil {
			return err
		}
	}
	l, err := lock(35 * time.Second)
	if err != nil {
		return err
	}
	defer l.Close()
	n := &Network{run: execRunner, logf: func(string, ...any) {}, statePath: statePath, hold: holding}
	n.loadState()
	return n.Cleanup()
}

func cmdDown([]string) error {
	if err := bringDown(); err != nil {
		return err
	}
	fmt.Println("Disconnected. Traffic uses the normal connection again.")
	return nil
}

func cmdUninstall(args []string) error {
	if err := syscall.Setuid(0); err != nil { // as in cmdEnableUI
		return err
	}
	if err := cmdDown(args); err != nil {
		return err
	}
	if err := removeUI(); err != nil {
		return err
	}
	if t, err := os.Readlink(linkPath); err == nil && t == binPath {
		_ = os.Remove(linkPath)
	}
	for _, p := range []string{plistPath, confPath, binPath, installTo, logPath} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	fmt.Println("Uninstalled.")
	return nil
}

type status struct {
	name, endpoint string
	handshake      time.Time
	rx, tx         uint64
}

func parseStatus(name string, r io.Reader) (s status, err error) {
	s.name = name
	sc := bufio.NewScanner(r)
	for sc.Scan() && sc.Text() != "" {
		k, v, _ := strings.Cut(sc.Text(), "=")
		switch k {
		case "endpoint":
			s.endpoint = v
		case "last_handshake_time_sec":
			if n, _ := strconv.ParseInt(v, 10, 64); n > 0 {
				s.handshake = time.Unix(n, 0)
			}
		case "rx_bytes":
			s.rx, _ = strconv.ParseUint(v, 10, 64)
		case "tx_bytes":
			s.tx, _ = strconv.ParseUint(v, 10, 64)
		}
	}
	return s, sc.Err()
}

func queryStatus() (status, error) {
	b, err := os.ReadFile(namePath)
	if err != nil {
		return status{}, err
	}
	name := strings.TrimSpace(string(b))
	c, err := net.DialTimeout("unix", "/var/run/wireguard/"+name+".sock", 2*time.Second)
	if err != nil {
		return status{}, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(c, "get=1\n\n"); err != nil {
		return status{}, err
	}
	return parseStatus(name, c)
}

func (s status) print(w io.Writer) {
	age := time.Since(s.handshake).Round(time.Second)
	switch {
	case s.handshake.IsZero():
		fmt.Fprintln(w, "Started, but the server has not answered yet")
	case age > 3*time.Minute:
		fmt.Fprintf(w, "Idle or unreachable: last handshake %v ago\n", age)
	default:
		fmt.Fprintf(w, "Connected: last handshake %v ago\n", age)
	}
	fmt.Fprintf(w, "Server %s, interface %s, received %.1f MB, sent %.1f MB\n", s.endpoint, s.name, float64(s.rx)/1e6, float64(s.tx)/1e6)
}

func cmdStatus([]string) error {
	s, err := queryStatus()
	if err != nil {
		if loaded() {
			return fmt.Errorf("starting or failing; see %s", logPath)
		}
		fmt.Println("Not connected")
		return nil
	}
	s.print(os.Stdout)
	return nil
}
