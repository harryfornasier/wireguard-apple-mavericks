#!/bin/sh
# Cross-compiles everything for OS X 10.9 into one preference pane, and zips it.
#   SDK    path of MacOSX10.9.sdk
#   CLANG  clang 3.4, the last that can build for garbage collection (-fobjc-gc),
#          which System Preferences sometimes uses
#   LD     a Mach-O lld, e.g. ld64.lld-18
set -eu
cd "$(dirname "$0")"
: "${SDK:?}" "${CLANG:?}" "${LD:=ld64.lld}"
out=../build
mkdir -p "$out"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
for f in WGClient WGMenu WGPane; do
	"$CLANG" -target x86_64-apple-macosx10.9 -isysroot "$SDK" -fobjc-gc -fno-objc-arc \
		-fstack-protector -Os -Wall -Wextra -Wno-unused-parameter -Werror -c $f.m -o "$tmp/$f.o"
done
link() {
	"$LD" -arch x86_64 -platform_version macos 10.9 10.9 -syslibroot "$SDK" \
		-framework AppKit -framework Foundation -lobjc -lSystem "$@"
}
pane=$out/WireGuard.prefPane/Contents
menu="$pane/Resources/WireGuard Menu.app/Contents"
rm -rf "$out/WireGuard.prefPane"
mkdir -p "$pane/MacOS" "$menu/MacOS"
link -bundle -framework PreferencePanes -o "$pane/MacOS/WireGuard" "$tmp/WGClient.o" "$tmp/WGPane.o"
link -pie -o "$menu/MacOS/WireGuard Menu" "$tmp/WGClient.o" "$tmp/WGMenu.o"
(cd .. && go run tools/setgc.go "build/WireGuard.prefPane/Contents/MacOS/WireGuard")
version=$(cat ../VERSION)
sed "s/@VERSION@/$version/" Pane-Info.plist > "$pane/Info.plist"
sed "s/@VERSION@/$version/" Menu-Info.plist > "$menu/Info.plist"
printf 'APPL????' > "$menu/PkgInfo"
cp Icon.png Icon@2x.png Large.png "$pane/Resources/"
# The pane installs the program from inside itself.
../build.sh
cp "$out/wg-mavericks" "$pane/Resources/"
../licenses.sh > "$pane/Resources/Licenses.txt"
chmod -R u=rwX,go=rX "$out/WireGuard.prefPane"
zip="WireGuard-Mavericks-$version.zip"
rm -f "$out/$zip"
(cd "$out" && zip -qrX "$zip" WireGuard.prefPane && sha256sum "$zip" > "$zip.sha256")
echo "built $out/$zip"
