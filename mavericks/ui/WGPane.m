// SPDX-License-Identifier: MIT

#import <PreferencePanes/PreferencePanes.h>
#import "WGClient.h"

#define WGTool @"/Library/Application Support/WireGuardMavericks/wg-mavericks"
#define WGLog @"/var/log/wg-mavericks.log"

enum { kWidth = 668, kHeight = 372, kRows = 6 };

@interface WGPaneView : NSView
@end
@implementation WGPaneView
- (BOOL)isFlipped { return YES; }
@end

@interface WireGuardPane : NSPreferencePane {
    NSImageView *_shield;
    NSTextField *_title, *_subtitle, *_values[kRows];
    NSButton *_toggle, *_lan, *_menu, *_import;
    WGMonitor *_monitor;
}
@end

@implementation WireGuardPane

- (NSTextField *)text:(NSString *)string frame:(NSRect)frame font:(NSFont *)font in:(NSView *)view
{
    NSTextField *field = [[[NSTextField alloc] initWithFrame:frame] autorelease];
    [field setStringValue:string];
    [field setFont:font];
    [field setEditable:NO];
    [field setBezeled:NO];
    [field setBordered:NO];
    [field setDrawsBackground:NO];
    [[field cell] setLineBreakMode:NSLineBreakByTruncatingTail];
    [view addSubview:field];
    return field;
}

- (NSButton *)button:(NSString *)title frame:(NSRect)frame action:(SEL)action check:(BOOL)check in:(NSView *)view
{
    NSButton *button = [[[NSButton alloc] initWithFrame:frame] autorelease];
    [button setTitle:title];
    [button setFont:[NSFont systemFontOfSize:13]];
    [button setButtonType:check ? NSSwitchButton : NSMomentaryPushInButton];
    if (!check) [button setBezelStyle:NSRoundedBezelStyle];
    [button setTarget:self];
    [button setAction:action];
    [view addSubview:button];
    return button;
}

- (NSView *)loadMainView
{
    NSView *view = [[[WGPaneView alloc] initWithFrame:NSMakeRect(0, 0, kWidth, kHeight)] autorelease];
    NSFont *plain = [NSFont systemFontOfSize:13], *small = [NSFont systemFontOfSize:11];

    _shield = [[[NSImageView alloc] initWithFrame:NSMakeRect(28, 20, 48, 48)] autorelease];
    [view addSubview:_shield];
    _title = [self text:@"" frame:NSMakeRect(88, 22, 400, 22) font:[NSFont boldSystemFontOfSize:16] in:view];
    _subtitle = [self text:@"" frame:NSMakeRect(88, 46, 430, 17) font:small in:view];
    [_subtitle setTextColor:[NSColor darkGrayColor]];
    _toggle = [self button:@"Connect" frame:NSMakeRect(524, 26, 122, 32) action:@selector(toggle:) check:NO in:view];

    NSBox *box = [[[NSBox alloc] initWithFrame:NSMakeRect(20, 82, kWidth - 40, 166)] autorelease];
    [box setTitlePosition:NSNoTitle];
    WGPaneView *inside = [[[WGPaneView alloc] initWithFrame:NSMakeRect(0, 0, kWidth - 44, 162)] autorelease];
    [box setContentView:inside];
    [view addSubview:box];
    NSString *names[kRows] = { @"Server:", @"Tunnel address:", @"DNS server:", @"Last contact:", @"Traffic:", @"Protection:" };
    int i;
    for (i = 0; i < kRows; i++) {
        CGFloat y = 10 + 24 * i;
        NSTextField *name = [self text:names[i] frame:NSMakeRect(10, y, 130, 18) font:plain in:inside];
        [name setAlignment:NSRightTextAlignment];
        _values[i] = [self text:@"–" frame:NSMakeRect(146, y, kWidth - 210, 18) font:plain in:inside];
        [_values[i] setSelectable:YES];
    }

    _lan = [self button:@"Keep printers and other devices on the local network reachable"
                  frame:NSMakeRect(22, 258, 600, 20) action:@selector(changeLAN:) check:YES in:view];
    _menu = [self button:@"Show WireGuard in the menu bar"
                   frame:NSMakeRect(22, 282, 600, 20) action:@selector(changeMenu:) check:YES in:view];
    _import = [self button:@"Import Profile…" frame:NSMakeRect(14, 322, 150, 32) action:@selector(import:) check:NO in:view];
    [self button:@"Show Log" frame:NSMakeRect(162, 322, 110, 32) action:@selector(showLog:) check:NO in:view];
    NSTextField *note = [self text:@"Once connected, WireGuard stays on, even after a restart, until you disconnect."
                             frame:NSMakeRect(280, 324, kWidth - 302, 30) font:small in:view];
    [[note cell] setWraps:YES];
    [[note cell] setLineBreakMode:NSLineBreakByWordWrapping];
    [note setAlignment:NSRightTextAlignment];
    [note setTextColor:[NSColor darkGrayColor]];

    _monitor = [[WGMonitor alloc] initWithDelegate:self];
    [self setMainView:view];
    [self mainViewDidLoad];
    [self monitorChanged:_monitor];
    return view;
}

- (void)willSelect { [_menu setState:WGShowsMenu() ? NSOnState : NSOffState]; }
- (void)didSelect { [_monitor start]; }
- (void)didUnselect { [_monitor stop]; }

- (NSString *)list:(NSString *)key
{
    id list = [[_monitor info] objectForKey:key];
    return [list isKindOfClass:[NSArray class]] && [list count] ? [list componentsJoinedByString:@", "] : @"–";
}

- (void)monitorChanged:(WGMonitor *)monitor
{
    NSDictionary *info = [monitor info];
    WGState state = [monitor state];
    NSString *busy = [monitor busy];
    BOOL denied = [[info objectForKey:@"denied"] boolValue];
    BOOL usable = !busy && !denied;
    BOOL full = [[info objectForKey:@"full"] boolValue], lan = [[info objectForKey:@"allow_lan"] boolValue];

    NSColor *color = [NSColor grayColor];
    if (state == WGConnected && !busy) color = [NSColor colorWithCalibratedRed:0.20 green:0.60 blue:0.25 alpha:1];
    else if (state >= WGConnecting || busy) color = [NSColor colorWithCalibratedRed:0.85 green:0.55 blue:0.10 alpha:1];
    [_shield setImage:WGShield(busy ? WGConnecting : state, 48, color)];

    NSString *error = [info objectForKey:@"error"];
    [_title setStringValue:busy ? busy : denied ? @"Not Allowed" : WGTitle(state)];
    [_subtitle setStringValue:busy ? @"" : error ? error : WGSubtitle(info)];
    [_toggle setTitle:state >= WGConnecting ? @"Disconnect" : @"Connect"];
    [_toggle setEnabled:usable && state >= WGOff];
    [_import setEnabled:usable && state != WGNoService];
    [_lan setEnabled:usable && state >= WGOff && full];
    [_lan setState:state >= WGOff && (!full || lan) ? NSOnState : NSOffState];

    NSString *protection = @"–";
    if (state >= WGOff)
        protection = !full ? @"Only addresses in the profile use the tunnel"
                   : lan ? @"Blocks traffic outside the tunnel, except the local network"
                         : @"Blocks all traffic outside the tunnel";
    NSString *server = [info objectForKey:@"server"];
    [_values[0] setStringValue:server ? server : @"–"];
    [_values[1] setStringValue:[self list:@"addresses"]];
    [_values[2] setStringValue:[self list:@"dns"]];
    [_values[3] setStringValue:WGLastContact(info)];
    [_values[4] setStringValue:WGTraffic(info)];
    [_values[5] setStringValue:protection];
}

- (void)monitor:(WGMonitor *)monitor failed:(NSString *)message
{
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

- (void)changeLAN:(id)sender
{
    [_monitor send:[_lan state] == NSOnState ? @"lan on" : @"lan off" label:@"Applying…"];
}

- (void)changeMenu:(id)sender
{
    BOOL show = [_menu state] == NSOnState;
    WGSetShowsMenu(show);
    if (show)
        [[NSWorkspace sharedWorkspace] launchApplication:
            [WGPanePath stringByAppendingPathComponent:@"Contents/Resources/WireGuard Menu.app"]];
    else
        [[NSDistributedNotificationCenter defaultCenter] postNotificationName:WGMenuHidden object:nil];
}

- (void)showLog:(id)sender { [[NSWorkspace sharedWorkspace] openFile:WGLog withApplication:@"Console"]; }

// Replacing the profile can redirect all traffic, so it needs an administrator.
- (void)import:(id)sender
{
    NSOpenPanel *panel = [NSOpenPanel openPanel];
    [panel setAllowedFileTypes:[NSArray arrayWithObject:@"conf"]];
    [panel setMessage:@"Choose a WireGuard profile. It replaces the current one."];
    [panel setPrompt:@"Import"];
    if ([panel runModal] != NSFileHandlingPanelOKButton) return;
    BOOL lan = [[[_monitor info] objectForKey:@"allow_lan"] boolValue];
    [_monitor setBusy:@"Importing…"];
    [self performSelectorInBackground:@selector(importWithArguments:) withObject:
        [NSArray arrayWithObjects:WGTool, lan ? @"--allow-lan" : @"--allow-lan=false", [[panel URL] path], nil]];
}

- (void)importWithArguments:(NSArray *)arguments
{
    NSAutoreleasePool *pool = [[NSAutoreleasePool alloc] init];
    NSMutableString *message = [NSMutableString string];
    @try {
        // The values are passed as arguments and quoted, never pasted into the script.
        NSTask *task = [[[NSTask alloc] init] autorelease];
        NSPipe *errors = [NSPipe pipe];
        [task setLaunchPath:@"/usr/bin/osascript"];
        [task setArguments:[[NSArray arrayWithObjects:
            @"-e", @"on run argv",
            @"-e", @"do shell script quoted form of (item 1 of argv) & \" import \" & quoted form of (item 2 of argv) & \" \" & quoted form of (item 3 of argv) with administrator privileges",
            @"-e", @"end run", nil] arrayByAddingObjectsFromArray:arguments]];
        [task setStandardError:errors];
        [task setStandardOutput:[NSFileHandle fileHandleWithNullDevice]];
        [task launch];
        NSData *data = [[errors fileHandleForReading] readDataToEndOfFile];
        [task waitUntilExit];
        NSString *text = [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease];
        if ([task terminationStatus] != 0 && [text rangeOfString:@"(-128)"].location == NSNotFound) { // -128: cancelled
            NSRange from = [text rangeOfString:@"wg-mavericks: "];
            [message setString:from.location != NSNotFound ? [text substringFromIndex:NSMaxRange(from)]
                             : [text length] ? text : @"The profile could not be imported."];
        }
    } @catch (NSException *e) {
        [message setString:@"The profile could not be imported."];
    }
    [self performSelectorOnMainThread:@selector(imported:) withObject:message waitUntilDone:NO];
    [pool release];
}

- (void)imported:(NSString *)message
{
    [_monitor setBusy:nil];
    [_monitor poll];
    if ([message length]) [self monitor:_monitor failed:message];
}

@end
