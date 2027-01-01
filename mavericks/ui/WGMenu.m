// SPDX-License-Identifier: MIT
//
// The menu bar item: a small background application inside the preference pane.

#import "WGClient.h"

@interface WGMenu : NSObject {
    NSStatusItem *_item;
    NSMenu *_menu;
    NSMenuItem *_title, *_detail, *_traffic, *_toggle;
    WGMonitor *_monitor;
}
@end

@implementation WGMenu

- (NSMenuItem *)add:(NSString *)title to:(NSMenu *)menu action:(SEL)action
{
    NSMenuItem *item = [[[NSMenuItem alloc] initWithTitle:title action:action keyEquivalent:@""] autorelease];
    [item setTarget:self];
    [item setEnabled:action != NULL];
    [menu addItem:item];
    return item;
}

- (void)applicationDidFinishLaunching:(NSNotification *)note
{
    NSMenu *menu = _menu = [[NSMenu alloc] initWithTitle:@"WireGuard"];
    [menu setAutoenablesItems:NO];
    _title = [self add:@"WireGuard" to:menu action:NULL];
    _detail = [self add:@"" to:menu action:NULL];
    _traffic = [self add:@"" to:menu action:NULL];
    [menu addItem:[NSMenuItem separatorItem]];
    _toggle = [self add:@"Connect" to:menu action:@selector(toggle:)];
    [menu addItem:[NSMenuItem separatorItem]];
    [self add:@"Open WireGuard Preferences…" to:menu action:@selector(openPane:)];

    _item = [[[NSStatusBar systemStatusBar] statusItemWithLength:NSSquareStatusItemLength] retain];
    [_item setHighlightMode:YES];
    [_item setMenu:menu];

    [[NSDistributedNotificationCenter defaultCenter] addObserver:self selector:@selector(hide:)
                                                            name:WGMenuHidden object:nil];
    _monitor = [[WGMonitor alloc] initWithDelegate:self];
    [self monitorChanged:_monitor];
    [_monitor start];
}

- (void)hide:(NSNotification *)note { [NSApp terminate:nil]; }

- (void)monitorChanged:(WGMonitor *)monitor
{
    NSDictionary *info = [monitor info];
    WGState state = [monitor state];
    // Another user's session, or uninstalled.
    if ([[info objectForKey:@"denied"] boolValue] ||
        (!info && ![[NSFileManager defaultManager] fileExistsAtPath:[[NSBundle mainBundle] bundlePath]])) {
        [NSApp terminate:nil];
        return;
    }
    NSString *busy = [monitor busy];
    [_title setTitle:[@"WireGuard: " stringByAppendingString:busy ? busy : WGTitle(state)]];
    [_detail setTitle:WGSubtitle(info)];
    // Plain on and off need no explanation.
    [_detail setHidden:busy != nil || state == WGOff || state == WGConnected];
    [_traffic setTitle:WGTraffic(info)];
    [_traffic setHidden:busy != nil || state < WGConnected];
    [_toggle setTitle:state >= WGConnecting ? @"Disconnect" : @"Connect"];
    [_toggle setEnabled:!busy && state >= WGOff];

    NSImage *icon = WGShield(busy ? WGConnecting : state, 18, [NSColor blackColor]);
    [icon setTemplate:YES];
    [_item setImage:icon];
    [_item setToolTip:[_title title]];
}

- (void)monitor:(WGMonitor *)monitor failed:(NSString *)message
{
    [NSApp activateIgnoringOtherApps:YES];
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    [alert setMessageText:@"WireGuard could not do that."];
    [alert setInformativeText:message];
    [alert runModal];
}

- (void)toggle:(id)sender
{
    if ([_monitor state] >= WGConnecting) [_monitor send:@"down" label:@"Disconnecting…"];
    else [_monitor send:@"up" label:@"Connecting…"];
}

- (void)openPane:(id)sender
{
    // Installed for one user or for all of them.
    NSString *pane = @"/Library/PreferencePanes/WireGuard.prefPane";
    NSString *own = [NSHomeDirectory() stringByAppendingPathComponent:@"Library/PreferencePanes/WireGuard.prefPane"];
    [[NSWorkspace sharedWorkspace] openFile:[[NSFileManager defaultManager] fileExistsAtPath:own] ? own : pane];
}

@end

int main(int argc, const char **argv)
{
    NSAutoreleasePool *pool = [[NSAutoreleasePool alloc] init];
    NSString *me = [[NSBundle mainBundle] bundleIdentifier];
    if (!WGShowsMenu()) return 0;
    if (me && [[NSRunningApplication runningApplicationsWithBundleIdentifier:me] count] > 1) return 0;
    [NSApplication sharedApplication];
    WGMenu *menu = [[WGMenu alloc] init];
    [NSApp setDelegate:(id)menu];
    [NSApp run];
    [menu release];
    [pool release];
    return 0;
}
