// SPDX-License-Identifier: MIT
//
// Shared by the preference pane and the menu bar item. Manual retain/release,
// and safe under garbage collection: System Preferences may run either way.

#import <Cocoa/Cocoa.h>

typedef enum { WGNoService, WGNoProfile, WGOff, WGConnecting, WGConnected, WGQuiet } WGState;

#define WGMenuPath @"/Library/Application Support/WireGuardMavericks/WireGuard Menu.app"
#define WGMenuHidden @"org.wireguard.mavericks.menuHidden"

// Sends one request to the control service and waits. nil if it is not running.
NSDictionary *WGAsk(NSString *request);

WGState WGStateOf(NSDictionary *info);
NSString *WGTitle(WGState state);
NSString *WGSubtitle(NSDictionary *info);
NSString *WGLastContact(NSDictionary *info);
NSString *WGTraffic(NSDictionary *info);
NSImage *WGShield(WGState state, CGFloat size, NSColor *color);
BOOL WGShowsMenu(void);
void WGSetShowsMenu(BOOL show);

@class WGMonitor;
@protocol WGMonitorDelegate
- (void)monitorChanged:(WGMonitor *)monitor;
- (void)monitor:(WGMonitor *)monitor failed:(NSString *)message;
@end

// Keeps asking for the status, off the main thread, and calls back on it.
@interface WGMonitor : NSObject {
    id _delegate; // not retained
    NSTimer *_timer;
    NSDictionary *_info;
    NSString *_busy; // what is being done, or nil
    BOOL _polling, _known;
}
- (id)initWithDelegate:(id)delegate;
- (void)setDelegate:(id)delegate;
- (void)start;
- (void)stop;
- (void)poll;
- (void)send:(NSString *)request label:(NSString *)label;
- (void)setBusy:(NSString *)label;
- (NSString *)busy;
- (NSDictionary *)info;
- (WGState)state;
- (BOOL)known; // NO until the first answer
@end
