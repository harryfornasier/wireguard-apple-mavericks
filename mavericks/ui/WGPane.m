// SPDX-License-Identifier: MIT

#import <PreferencePanes/PreferencePanes.h>
#import "WGClient.h"
#include <unistd.h>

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
    NSButton *_toggle, *_lan, *_menu, *_import, *_uninstall;
    WGMonitor *_monitor;
}
@end

@implementation WireGuardPane

- (void)dealloc
{
    [_monitor setDelegate:nil];
    [_monitor stop];
    [_monitor release];
    [super dealloc];
}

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
    _uninstall = [self push:@"Uninstall…" right:kWidth y:304 action:@selector(uninstall:) in:view];
    [_uninstall setFrameOrigin:NSMakePoint(kBoxLeft - 6, 304)];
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

- (NSString *)version
{
    NSString *version = [[NSBundle bundleForClass:[self class]] objectForInfoDictionaryKey:@"CFBundleShortVersionString"];
    return version ? version : @"";
}

// The background service comes inside this pane, and is installed or updated from it.
- (BOOL)needsSetup
{
    NSDictionary *info = [_monitor info];
    return [_monitor known] && ![[info objectForKey:@"denied"] boolValue]
        && ![[self version] isEqual:[info objectForKey:@"version"]];
}

- (void)monitorChanged:(WGMonitor *)monitor
{
    NSDictionary *info = [monitor info];
    WGState state = [monitor state];
    NSString *busy = [monitor busy];
    BOOL denied = [[info objectForKey:@"denied"] boolValue];
    BOOL known = [monitor known], setup = [self needsSetup], missing = setup && !info;
    BOOL usable = known && !busy && !denied;
    BOOL full = [[info objectForKey:@"full"] boolValue], lan = [[info objectForKey:@"allow_lan"] boolValue];

    BOOL waiting = busy || !known || state == WGConnecting;
    if (waiting) [_spinner startAnimation:nil];
    else [_spinner stopAnimation:nil];
    [_light setHidden:waiting];
    [_light setImage:[NSImage imageNamed:state == WGConnected ? NSImageNameStatusAvailable
                                       : state == WGQuiet ? NSImageNameStatusPartiallyAvailable
                                                              : NSImageNameStatusNone]];

    NSString *error = [info objectForKey:@"error"];
    [_title setStringValue:busy ? busy : !known ? @"Checking…" : denied ? @"Not Allowed" : missing ? @"Not Installed" : WGTitle(state)];
    [_subtitle setStringValue:busy || !known ? @"" : error ? error
                            : missing ? @"Click Install to set up the background service. You need an administrator password."
                            : setup ? @"Click Update to finish installing the new version. You stay connected."
                            : WGSubtitle(info)];
    [_toggle setTitle:missing ? @"Install…" : setup ? @"Update…" : state >= WGConnecting ? @"Disconnect" : @"Connect"];
    [_toggle setEnabled:usable && (setup || state >= WGOff)];
    [_import setEnabled:usable && !setup];
    [_uninstall setEnabled:usable && !missing];
    [_menu setEnabled:!missing];
    [_lan setEnabled:usable && !setup && state >= WGOff && full];
    [_lan setState:state >= WGOff && (!full || lan) ? NSOnState : NSOffState];

    NSString *server = [info objectForKey:@"server"];
    [_values[0] setStringValue:server ? server : @"–"];
    [_values[1] setStringValue:[self list:@"addresses"]];
    [_values[2] setStringValue:[self list:@"dns"]];
    [_values[3] setStringValue:WGLastContact(info)];
    [_values[4] setStringValue:WGTraffic(info)];
}

- (void)say:(NSString *)title text:(NSString *)text
{
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    [alert setMessageText:title];
    [alert setInformativeText:text];
    NSWindow *window = [[self mainView] window];
    if (window) [alert beginSheetModalForWindow:window modalDelegate:nil didEndSelector:NULL contextInfo:NULL];
    else [alert runModal];
}

- (void)monitor:(WGMonitor *)monitor failed:(NSString *)message
{
    [self say:@"WireGuard could not do that." text:message];
}

- (void)toggle:(id)sender
{
    if ([self needsSetup]) [self install];
    else if ([_monitor state] >= WGConnecting) [_monitor send:@"down" label:@"Disconnecting…"];
    else [_monitor send:@"up" label:@"Connecting…"];
}

- (void)install
{
    NSString *tool = [[NSBundle bundleForClass:[self class]] pathForResource:@"wg-mavericks" ofType:nil];
    if (!tool) return;
    [self admin:[NSArray arrayWithObjects:tool, @"enable-ui", [NSString stringWithFormat:@"%u", getuid()], nil]
          label:@"Installing…" done:@selector(installed)];
}

- (void)installed
{
    if (!WGShowsMenu()) return;
    // An older one has to quit before the new one can start.
    [[NSDistributedNotificationCenter defaultCenter] postNotificationName:WGMenuHidden object:nil];
    [self performSelector:@selector(openMenu) withObject:nil afterDelay:1.5];
}

- (void)openMenu { [[NSWorkspace sharedWorkspace] launchApplication:WGMenuPath]; }

- (void)uninstall:(id)sender
{
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    [alert setMessageText:@"Uninstall WireGuard?"];
    [alert setInformativeText:@"This disconnects and removes WireGuard from this Mac, including the imported profile and its private key."];
    [alert addButtonWithTitle:@"Uninstall"];
    [alert addButtonWithTitle:@"Cancel"];
    [alert beginSheetModalForWindow:[[self mainView] window] modalDelegate:self
                     didEndSelector:@selector(uninstallAlert:ended:context:) contextInfo:NULL];
}

- (void)uninstallAlert:(NSAlert *)alert ended:(NSInteger)code context:(void *)context
{
    if (code != NSAlertFirstButtonReturn) return;
    [self admin:[NSArray arrayWithObjects:WGTool, @"uninstall", nil] label:@"Uninstalling…" done:@selector(uninstalled)];
}

- (void)uninstalled
{
    // The tool removes the pane for all users; this is the one for a single user.
    NSString *me = [[NSBundle bundleForClass:[self class]] bundlePath];
    if ([me hasPrefix:[NSHomeDirectory() stringByAppendingPathComponent:@"Library/PreferencePanes"]])
        [[NSFileManager defaultManager] removeItemAtPath:me error:NULL];
    [self say:@"WireGuard is uninstalled." text:@"Quit System Preferences to finish."];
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
        [self openMenu];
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
    [self admin:[NSArray arrayWithObjects:WGTool, @"import", lan ? @"--allow-lan" : @"--allow-lan=false", path, nil]
          label:@"Importing…" done:@selector(imported)];
}

- (void)imported
{
    [self say:@"The profile was imported."
         text:@"The file you chose still contains your private key. Delete it if you no longer need it."];
}

// Runs a command as root, after the system has asked for an administrator.
- (void)admin:(NSArray *)command label:(NSString *)label done:(SEL)done
{
    [_monitor setBusy:label];
    [self performSelectorInBackground:@selector(runAdmin:) withObject:
        [NSDictionary dictionaryWithObjectsAndKeys:command, @"command", NSStringFromSelector(done), @"done", nil]];
}

- (void)runAdmin:(NSDictionary *)job
{
    NSAutoreleasePool *pool = [[NSAutoreleasePool alloc] init];
    NSMutableDictionary *result = [NSMutableDictionary dictionary];
    @try {
        // The words are passed as arguments and quoted, never pasted into the script.
        NSTask *task = [[[NSTask alloc] init] autorelease];
        NSPipe *errors = [NSPipe pipe];
        [task setLaunchPath:@"/usr/bin/osascript"];
        [task setArguments:[[NSArray arrayWithObjects:
            @"-e", @"on run argv",
            @"-e", @"set line_ to \"\"",
            @"-e", @"repeat with word_ in argv",
            @"-e", @"set line_ to line_ & quoted form of (contents of word_) & \" \"",
            @"-e", @"end repeat",
            @"-e", @"do shell script line_ with administrator privileges",
            @"-e", @"end run", nil] arrayByAddingObjectsFromArray:[job objectForKey:@"command"]]];
        [task setStandardError:errors];
        [task setStandardOutput:[NSFileHandle fileHandleWithNullDevice]];
        [task launch];
        NSData *data = [[errors fileHandleForReading] readDataToEndOfFile];
        [task waitUntilExit];
        NSString *text = [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease];
        if ([task terminationStatus] == 0) {
            [result setObject:[job objectForKey:@"done"] forKey:@"done"];
        } else if ([text rangeOfString:@"(-128)"].location == NSNotFound) { // -128: cancelled
            NSRange from = [text rangeOfString:@"wg-mavericks: "];
            [result setObject:from.location != NSNotFound ? [text substringFromIndex:NSMaxRange(from)]
                            : [text length] ? text : @"The command failed." forKey:@"error"];
        }
    } @catch (NSException *e) {
        [result setObject:@"The command could not be run." forKey:@"error"];
    }
    [self performSelectorOnMainThread:@selector(adminFinished:) withObject:result waitUntilDone:NO];
    [pool release];
}

- (void)adminFinished:(NSDictionary *)result
{
    [_monitor setBusy:nil];
    [_monitor poll];
    NSString *error = [result objectForKey:@"error"], *done = [result objectForKey:@"done"];
    if (error) [self monitor:_monitor failed:error];
    else if (done) [self performSelector:NSSelectorFromString(done)];
}

@end
