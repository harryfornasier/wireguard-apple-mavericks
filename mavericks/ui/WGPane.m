// SPDX-License-Identifier: MIT

#import <PreferencePanes/PreferencePanes.h>
#import "WGClient.h"

#define WGTool @"/Library/Application Support/WireGuardMavericks/wg-mavericks"
#define WGLog @"/var/log/wg-mavericks.log"

// Laid out like a VPN service in the Network pane.
enum { kWidth = 668, kHeight = 346, kRows = 5, kBoxLeft = 170, kRight = 20, kLabel = 118, kValue = 124 };

@interface WGPaneView : NSView
@end
@implementation WGPaneView
- (BOOL)isFlipped { return YES; }
@end

@interface WireGuardPane : NSPreferencePane {
    NSTextField *_title, *_subtitle, *_values[kRows];
    NSImageView *_light;
    NSProgressIndicator *_spinner;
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

- (NSTextField *)label:(NSString *)string y:(CGFloat)y in:(NSView *)view
{
    NSTextField *label = [self text:string frame:NSMakeRect(0, y, kLabel, 17) font:[NSFont systemFontOfSize:13] in:view];
    [label setAlignment:NSRightTextAlignment];
    return label;
}

- (NSButton *)checkbox:(NSString *)title y:(CGFloat)y action:(SEL)action in:(NSView *)view
{
    NSButton *button = [[[NSButton alloc] initWithFrame:NSMakeRect(kBoxLeft, y, 400, 18)] autorelease];
    [button setButtonType:NSSwitchButton];
    [button setTitle:title];
    [button setFont:[NSFont systemFontOfSize:13]];
    [button sizeToFit];
    [button setTarget:self];
    [button setAction:action];
    [view addSubview:button];
    return button;
}

// A push button whose visible edge ends at `right`. Returns it sized for `title`.
// The frame of a rounded button is 6 points wider than what is drawn, on each side.
- (NSButton *)push:(NSString *)title right:(CGFloat)right y:(CGFloat)y action:(SEL)action in:(NSView *)view
{
    NSButton *button = [[[NSButton alloc] initWithFrame:NSMakeRect(0, y, 100, 32)] autorelease];
    [button setButtonType:NSMomentaryPushInButton];
    [button setBezelStyle:NSRoundedBezelStyle];
    [button setTitle:title];
    [button setFont:[NSFont systemFontOfSize:13]];
    [button sizeToFit];
    CGFloat width = MAX(NSWidth([button frame]) + 12, 96);
    [button setFrame:NSMakeRect(right + 6 - width, y, width, 32)];
    [button setTarget:self];
    [button setAction:action];
    [view addSubview:button];
    return button;
}

- (NSView *)loadMainView
{
    NSView *view = [[[WGPaneView alloc] initWithFrame:NSMakeRect(0, 0, kWidth, kHeight)] autorelease];
    NSFont *bold = [NSFont boldSystemFontOfSize:13], *plain = [NSFont systemFontOfSize:13];
    NSFont *small = [NSFont systemFontOfSize:[NSFont smallSystemFontSize]];

    NSImageView *icon = [[[NSImageView alloc] initWithFrame:NSMakeRect(37, 30, 96, 96)] autorelease];
    NSString *path = [[NSBundle bundleForClass:[self class]] pathForResource:@"Large" ofType:@"png"];
    NSImage *image = path ? [[[NSImage alloc] initWithContentsOfFile:path] autorelease] : nil;
    [image setSize:NSMakeSize(96, 96)];
    [icon setImage:image];
    [view addSubview:icon];
    [[self text:@"WireGuard" frame:NSMakeRect(20, 134, 130, 17) font:bold in:view] setAlignment:NSCenterTextAlignment];

    // NSBox draws 3 points inside its frame.
    NSBox *box = [[[NSBox alloc] initWithFrame:NSMakeRect(kBoxLeft - 3, 16, kWidth - kBoxLeft - kRight + 6, 226)] autorelease];
    [box setTitlePosition:NSNoTitle];
    [box setContentViewMargins:NSMakeSize(0, 0)];
    CGFloat width = kWidth - kBoxLeft - kRight;
    WGPaneView *inside = [[[WGPaneView alloc] initWithFrame:NSMakeRect(0, 0, width, 220)] autorelease];
    [box setContentView:inside];
    [view addSubview:box];

    [self label:@"Status:" y:16 in:inside];
    _light = [[[NSImageView alloc] initWithFrame:NSMakeRect(kValue + 2, 16, 16, 16)] autorelease];
    [inside addSubview:_light];
    _spinner = [[[NSProgressIndicator alloc] initWithFrame:NSMakeRect(kValue + 2, 16, 16, 16)] autorelease];
    [_spinner setStyle:NSProgressIndicatorSpinningStyle];
    [_spinner setControlSize:NSSmallControlSize];
    [_spinner setDisplayedWhenStopped:NO];
    [inside addSubview:_spinner];
    _title = [self text:@"" frame:NSMakeRect(kValue + 20, 16, width - kValue - 40, 17) font:bold in:inside];
    _subtitle = [self text:@"" frame:NSMakeRect(kValue, 36, width - kValue - 20, 28) font:small in:inside];
    [[_subtitle cell] setWraps:YES];
    [[_subtitle cell] setLineBreakMode:NSLineBreakByWordWrapping];

    NSString *names[kRows] = { @"Server:", @"IP Address:", @"DNS Server:", @"Last Contact:", @"Traffic:" };
    int i;
    for (i = 0; i < kRows; i++) {
        CGFloat y = 70 + 21 * i;
        [self label:names[i] y:y in:inside];
        _values[i] = [self text:@"" frame:NSMakeRect(kValue, y, width - kValue - 20, 17) font:plain in:inside];
        [_values[i] setSelectable:YES];
    }
    // Sized for the longer of its two titles.
    _toggle = [self push:@"Disconnect" right:width - 14 y:181 action:@selector(toggle:) in:inside];
    [_toggle setToolTip:@"WireGuard stays on, even after a restart, until you disconnect."];

    _lan = [self checkbox:@"Allow access to devices on the local network" y:252 action:@selector(changeLAN:) in:view];
    [_lan setToolTip:@"Keeps printers and file servers reachable while all other traffic uses the tunnel."];
    _menu = [self checkbox:@"Show WireGuard status in menu bar" y:274 action:@selector(changeMenu:) in:view];

    _import = [self push:@"Import Profile…" right:kWidth - kRight y:304 action:@selector(import:) in:view];
    [self push:@"Show Log" right:NSMinX([_import frame]) y:304 action:@selector(showLog:) in:view];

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

    BOOL waiting = busy || state == WGConnecting;
    if (waiting) [_spinner startAnimation:nil];
    else [_spinner stopAnimation:nil];
    [_light setHidden:waiting];
    [_light setImage:[NSImage imageNamed:state == WGConnected ? NSImageNameStatusAvailable
                                       : state == WGQuiet ? NSImageNameStatusPartiallyAvailable
                                       : state == WGNoService ? NSImageNameStatusUnavailable
                                                              : NSImageNameStatusNone]];

    NSString *error = [info objectForKey:@"error"];
    [_title setStringValue:busy ? busy : denied ? @"Not Allowed" : WGTitle(state)];
    [_subtitle setStringValue:busy ? @"" : error ? error : WGSubtitle(info)];
    [_toggle setTitle:state >= WGConnecting ? @"Disconnect" : @"Connect"];
    [_toggle setEnabled:usable && state >= WGOff];
    [_import setEnabled:usable && state != WGNoService];
    [_lan setEnabled:usable && state >= WGOff && full];
    [_lan setState:state >= WGOff && (!full || lan) ? NSOnState : NSOffState];

    NSString *server = [info objectForKey:@"server"];
    [_values[0] setStringValue:server ? server : @"–"];
    [_values[1] setStringValue:[self list:@"addresses"]];
    [_values[2] setStringValue:[self list:@"dns"]];
    [_values[3] setStringValue:WGLastContact(info)];
    [_values[4] setStringValue:WGTraffic(info)];
}

- (void)monitor:(WGMonitor *)monitor failed:(NSString *)message
{
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    [alert setMessageText:@"WireGuard could not do that."];
    [alert setInformativeText:message];
    NSWindow *window = [[self mainView] window];
    if (window) [alert beginSheetModalForWindow:window modalDelegate:nil didEndSelector:NULL contextInfo:NULL];
    else [alert runModal];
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
#ifdef __BLOCKS__
    [panel beginSheetModalForWindow:[[self mainView] window] completionHandler:^(NSInteger result) {
        if (result == NSFileHandlingPanelOKButton) [self importFile:[[panel URL] path]];
    }];
#else
    if ([panel runModal] == NSFileHandlingPanelOKButton) [self importFile:[[panel URL] path]];
#endif
}

- (void)importFile:(NSString *)path
{
    BOOL lan = [[[_monitor info] objectForKey:@"allow_lan"] boolValue];
    [_monitor setBusy:@"Importing…"];
    [self performSelectorInBackground:@selector(importWithArguments:) withObject:
        [NSArray arrayWithObjects:WGTool, lan ? @"--allow-lan" : @"--allow-lan=false", path, nil]];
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
