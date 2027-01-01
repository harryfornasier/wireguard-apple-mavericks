# wg-mavericks

Runs one WireGuard profile, such as one exported from a UniFi gateway, for the
whole system on OS X 10.9 Mavericks. The protocol is upstream
[wireguard-go](https://git.zx2c4.com/wireguard-go/); this adds the Mavericks
build, routes, DNS, firewall and launchd job.

To install it, see the [main README](../README.md).

## Command line

The program is in the pane, at `WireGuard.prefPane/Contents/Resources/wg-mavericks`. It
also works without the pane:

    ./wg-mavericks check home.conf            # shows the plan, changes nothing
    sudo ./wg-mavericks install home.conf
    sudo wg-mavericks up
    sudo wg-mavericks status
    sudo wg-mavericks down
    sudo wg-mavericks uninstall

`up` lasts across restarts until `down`. The log is `/var/log/wg-mavericks.log`.

To change a profile: `sudo wg-mavericks import new.conf`. It reconnects if it was on,
and the firewall stays up in between.

## What it does

- **Full tunnel** (`AllowedIPs` has `0.0.0.0/0`): a pf firewall anchor blocks
  everything outside the tunnel, from before the tunnel starts until `down`. If
  the tunnel fails or crashes, traffic stays blocked. This includes the local
  network; use `install --allow-lan` to keep printers and file servers reachable.
- **Split tunnel**: only the listed addresses are tunnelled; no firewall.
- **DNS**: the profile's servers are used for all lookups.
- **IPv6**: tunnelled if the profile has an IPv6 address and route. Otherwise a
  full tunnel blocks it.

## The pane and the control service

The pane runs its own copy of the program as root, once, through the system's
administrator prompt (`enable-ui <user ID>`). That installs a root service,
`org.wireguard.mavericks.control`. It listens on `/var/run/wg-mavericks.sock`, asks the
kernel who is calling, and serves only root and the user who installed it. It accepts
only `status`, `up`, `down`, `lan on` and `lan off`.

| Installed | |
|---|---|
| `/Library/Application Support/WireGuardMavericks` | program, menu bar item, profile (root only) |
| `/Library/LaunchDaemons/org.wireguard.mavericks*.plist` | tunnel and control service |
| `/Library/LaunchAgents/org.wireguard.mavericks.menu.plist` | menu bar item |
| `/usr/bin/wg-mavericks` | link to the program |
| `/var/log/wg-mavericks.log` | log |

`uninstall` removes all of it.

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

`ui/build.sh` builds everything into the pane and zips it; the top of that file lists
the compiler and SDK it needs. The version is in `VERSION`.

Tests: `go test ./...`
