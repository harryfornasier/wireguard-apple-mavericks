#!/bin/sh
# Installs WireGuard for the account that runs this, and keeps the current
# profile and connection. Run it with: sudo ./install.sh
set -eu
PATH=/usr/bin:/bin:/usr/sbin:/sbin
here=$(cd "$(dirname "$0")" && pwd)
pane=/Library/PreferencePanes/WireGuard.prefPane
agent=org.wireguard.mavericks.menu.plist

if [ "$(id -u)" != 0 ] || [ "${SUDO_UID:-0}" = 0 ]; then
	echo "Run this from your own account, with: sudo ./install.sh" >&2
	exit 1
fi
if pgrep -x "System Preferences" >/dev/null; then
	echo "Quit System Preferences first, then run this again." >&2
	exit 1
fi

"$here/wg-mavericks" enable-ui "$SUDO_UID"

killall "WireGuard Menu" 2>/dev/null || true
mkdir -p /Library/PreferencePanes /Library/LaunchAgents
rm -rf "$pane"
ditto --noqtn "$here/WireGuard.prefPane" "$pane"
chown -R root:wheel "$pane"
chmod -R u=rwX,go=rX "$pane"
install -o root -g wheel -m 644 "$pane/Contents/Resources/$agent" "/Library/LaunchAgents/$agent"
sleep 1
sudo -u "#$SUDO_UID" open "$pane/Contents/Resources/WireGuard Menu.app" ||
	echo "The menu bar item will appear the next time you log in."
echo "Installed. WireGuard is now in the menu bar and in System Preferences."
