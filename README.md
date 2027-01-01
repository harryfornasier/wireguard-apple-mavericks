<img src="mavericks/ui/Large.png" width="96" alt="">

# WireGuard for OS X Mavericks

A WireGuard VPN for the whole system on OS X 10.9, with a System Preferences pane and
a menu bar item. The official app needs a much newer macOS.

The tunnel itself is upstream [wireguard-go](https://git.zx2c4.com/wireguard-go/).
This project adds the Mavericks build, routes, DNS, firewall and interface.

> Unofficial. Not made or endorsed by the WireGuard project. WireGuard is a registered
> trademark of Jason A. Donenfeld.

## Install

You need OS X 10.9 on a 64-bit Intel Mac, and a WireGuard profile (a `.conf` file) from
your VPN server, router or provider.

1. Download the zip from [Releases](../../releases) and open it.
2. Double-click **WireGuard.prefPane** and let System Preferences install it.
   The app is not signed. If OS X refuses to open it, Control-click it and choose Open.
3. In the WireGuard pane, click **Install…** and enter an administrator password.
4. Click **Import Profile…**, choose your `.conf` file, then click **Connect**.

Afterwards, delete the `.conf` file you imported if you do not need it: it contains
your private key.

**Update:** quit System Preferences, install the new pane the same way, then click
**Update…**. Your profile is kept. The new version is used from the next time you connect.

**Uninstall:** click **Uninstall…** in the pane. This also deletes the imported profile.
Removing only the pane from System Preferences leaves the background service behind.

## What to expect

- It stays connected, even after a restart, until you disconnect.
- If your profile sends all traffic through the VPN (`AllowedIPs = 0.0.0.0/0`),
  everything outside the tunnel is blocked while it is on, even if the VPN fails.
  Printers and file servers need "Allow access to devices on the local network".
- Wi-Fi login pages are blocked too. Disconnect, log in, then connect again.
- One profile, with one server. Profiles with commands such as `PostUp` are refused.

## Privacy and security

- No analytics, update checks or other connections. It talks only to your VPN server,
  and to your DNS server to look it up if the profile gives a host name.
- The profile, with your private key, is stored on your Mac, readable only by root.
  The key is never shown or logged.
- The log names your VPN server and networks you have used. Only root and the account
  that installed the app can read it. It is emptied when it passes 2 MB. Check it before
  sharing it.
- The account that installed the app can connect and disconnect without a password, so
  programs running in that account can too. Changing the profile needs an administrator.
- After a restart, there is a short time before the VPN starts when traffic is not
  protected. If the server is a host name, DNS lookups are let through until it is found.
- Mavericks itself no longer gets security updates. A VPN does not change that.

## Status

An early release. The VPN, preference pane and menu bar item have been used on a real
10.9 Mac with a UniFi gateway. The one-click installer in 0.5.0 is new and has not yet
been tried on a real Mac.

## More

- [mavericks/README.md](mavericks/README.md): command line, how it works, building
- [README-upstream.md](README-upstream.md): the upstream iOS and macOS app this
  repository was forked from; its code is unchanged and not used here

MIT licensed; see [COPYING](COPYING).
