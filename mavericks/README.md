# wg-mavericks

Runs one WireGuard profile, such as one exported from a UniFi gateway, for the
whole system on OS X 10.9 Mavericks. The protocol is upstream
[wireguard-go](https://git.zx2c4.com/wireguard-go/); this adds the Mavericks
build, routes, DNS, firewall and launchd job.

**Status:** the tunnel works on a real 10.9 Mac with a UniFi gateway. The
preference pane and menu bar item have been run only under GNUstep so far.

## Preference pane and menu bar

Quit System Preferences, then, from the unpacked folder:

    sudo ./install.sh

This keeps an existing profile and does not interrupt a running tunnel. It adds a
WireGuard pane to System Preferences and a menu bar item to connect and disconnect.

- Only root and the account that ran the installer can control the tunnel, and that
  account needs no password to do so. Programs it runs can therefore also switch
  the tunnel off.
- Importing a profile asks for an administrator, because it can redirect all traffic.
- A root service, `org.wireguard.mavericks.control`, listens on
  `/var/run/wg-mavericks.sock` and checks who is asking. It accepts only status, up,
  down and the local network setting.

## Command line

    ./wg-mavericks check home.conf            # shows the plan, changes nothing
    sudo ./wg-mavericks install home.conf
    sudo wg-mavericks up
    sudo wg-mavericks status
    sudo wg-mavericks down
    sudo wg-mavericks uninstall

`up` lasts across restarts until `down`. The log is `/var/log/wg-mavericks.log`.

To change a profile: `down`, `install` the new one, `up`.

## What it does

- **Full tunnel** (`AllowedIPs` has `0.0.0.0/0`): a pf firewall anchor blocks
  everything outside the tunnel, from before the tunnel starts until `down`. If
  the tunnel fails or crashes, traffic stays blocked. This includes the local
  network; use `install --allow-lan` to keep printers and file servers reachable.
- **Split tunnel**: only the listed addresses are tunnelled; no firewall.
- **DNS**: the profile's servers are used for all lookups.
- **IPv6**: tunnelled if the profile has an IPv6 address and route. Otherwise a
  full tunnel blocks it.

Files: `/Library/Application Support/WireGuardMavericks` (the profile is readable
by root only), `/Library/LaunchDaemons/org.wireguard.mavericks.plist`, and a link
in `/usr/bin`. The pane adds `/Library/PreferencePanes/WireGuard.prefPane`, a second
LaunchDaemon and a LaunchAgent. `sudo wg-mavericks uninstall` removes all of it.

## Limits

- One profile with one peer. `PostUp`, `Table` and other unknown settings are refused.
- At start the firewall is briefly limited to DNS plus DHCP if the endpoint is a
  host name, because it has to be looked up. The name is looked up only once: if
  your home address changes, run `down` and `up`.
- Wi-Fi login pages are blocked by a full tunnel. Run `down`, log in, then `up`.
- If the network you are on uses the same addresses as your home network, those
  addresses stay local.
- It needs the stock `/etc/pf.conf`, which evaluates the `com.apple/*` anchors.

## Build

Any machine with Go: `./build.sh`. It builds with Go 1.27.5 and replaces, for this
build only, the few standard library functions that need OS X 10.10 or later. It
also takes random numbers from `/dev/urandom` rather than `arc4random`. The build
fails if the result needs a symbol that is not in `symbols-10.9.txt`, which was
checked against the 10.9 SDK.

`ui/build.sh` builds the preference pane and menu bar item; see the top of that file.

Tests: `go test ./...`
