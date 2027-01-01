// SPDX-License-Identifier: MIT

#import "WGClient.h"
#include <string.h>
#include <sys/socket.h>
#include <sys/time.h>
#include <sys/un.h>
#include <unistd.h>

#ifndef WG_SOCKET
#define WG_SOCKET "/var/run/wg-mavericks.sock"
#endif

NSDictionary *WGAsk(NSString *request)
{
    int fd = socket(AF_UNIX, SOCK_STREAM, 0);
    if (fd < 0) return nil;
    struct timeval limit = { 100, 0 };
    setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &limit, sizeof limit);
    setsockopt(fd, SOL_SOCKET, SO_SNDTIMEO, &limit, sizeof limit);
#ifdef SO_NOSIGPIPE
    int on = 1;
    setsockopt(fd, SOL_SOCKET, SO_NOSIGPIPE, &on, sizeof on);
#endif
    struct sockaddr_un addr;
    memset(&addr, 0, sizeof addr);
    addr.sun_family = AF_UNIX;
    strncpy(addr.sun_path, WG_SOCKET, sizeof addr.sun_path - 1);
    NSMutableData *reply = [NSMutableData data];
    if (connect(fd, (struct sockaddr *)&addr, sizeof addr) == 0) {
        // A refusal can arrive before the request is read, so write errors
        // are not fatal: there may still be a reply.
        NSData *line = [[request stringByAppendingString:@"\n"] dataUsingEncoding:NSUTF8StringEncoding];
        (void)!write(fd, [line bytes], [line length]);
        char buf[4096];
        ssize_t n;
        while ((n = read(fd, buf, sizeof buf)) > 0 && [reply length] < 65536)
            [reply appendBytes:buf length:n];
    }
    close(fd);
    if ([reply length] == 0) return nil;
    id info = [NSJSONSerialization JSONObjectWithData:reply options:0 error:NULL];
    return [info isKindOfClass:[NSDictionary class]] ? info : nil;
}

static BOOL WGFlag(NSDictionary *info, NSString *key) { return [[info objectForKey:key] boolValue]; }

WGState WGStateOf(NSDictionary *info)
{
    if (!info) return WGNoService;
    if (!WGFlag(info, @"installed")) return WGNoProfile;
    if (!WGFlag(info, @"on")) return WGOff;
    long long age = [[info objectForKey:@"handshake_age"] longLongValue];
    if (age < 0) return WGConnecting;
    return age <= 180 ? WGConnected : WGQuiet; // in use, it renews every 2 minutes
}

NSString *WGTitle(WGState state)
{
    switch (state) {
    case WGNoService: return @"Not Available";
    case WGNoProfile: return @"No Profile";
    case WGOff: return @"Off";
    case WGConnecting: return @"Connecting…";
    case WGConnected: return @"Connected";
    case WGQuiet: return @"Idle";
    }
    return @"";
}

NSString *WGSubtitle(NSDictionary *info)
{
    BOOL full = WGFlag(info, @"full");
    switch (WGStateOf(info)) {
    case WGNoService: return @"The WireGuard service is not running.";
    case WGNoProfile: return @"Import a WireGuard profile to get started.";
    case WGOff: return @"Traffic uses your normal connection.";
    case WGConnecting:
        return full ? @"Other traffic is blocked until the server answers." : @"Waiting for the server to answer.";
    case WGConnected:
        if (full && WGFlag(info, @"allow_lan")) return @"All traffic goes through the tunnel, except on the local network.";
        return full ? @"All traffic goes through the tunnel." : @"Traffic to your private network goes through the tunnel.";
    case WGQuiet: return @"The server has not been heard from recently. This is normal when idle.";
    }
    return @"";
}

NSString *WGLastContact(NSDictionary *info)
{
    WGState state = WGStateOf(info);
    if (state < WGConnecting) return @"–";
    if (state == WGConnecting) return @"Not yet";
    long long s = [[info objectForKey:@"handshake_age"] longLongValue];
    if (s < 60) return @"Less than a minute ago";
    if (s < 7200) return [NSString stringWithFormat:@"%lld minute%@ ago", s / 60, s / 60 == 1 ? @"" : @"s"];
    return [NSString stringWithFormat:@"%lld hours ago", s / 3600];
}

static NSString *WGBytes(NSNumber *number)
{
    double n = [number doubleValue];
    if (n < 1e6) return [NSString stringWithFormat:@"%.0f KB", n / 1e3];
    if (n < 1e9) return [NSString stringWithFormat:@"%.1f MB", n / 1e6];
    return [NSString stringWithFormat:@"%.2f GB", n / 1e9];
}

NSString *WGTraffic(NSDictionary *info)
{
    if (WGStateOf(info) < WGConnecting) return @"–";
    return [NSString stringWithFormat:@"%@ received, %@ sent",
            WGBytes([info objectForKey:@"rx"]), WGBytes([info objectForKey:@"tx"])];
}

// A shield: outlined when off, dotted while connecting, filled with a tick when on.
NSImage *WGShield(WGState state, CGFloat size, NSColor *color)
{
    NSImage *image = [[[NSImage alloc] initWithSize:NSMakeSize(size, size)] autorelease];
    [image lockFocus];
    NSAffineTransform *scale = [NSAffineTransform transform];
    [scale scaleBy:size / 18.0];
    [scale concat];
    NSBezierPath *shield = [NSBezierPath bezierPath];
    [shield moveToPoint:NSMakePoint(9, 16.5)];
    [shield curveToPoint:NSMakePoint(15, 14) controlPoint1:NSMakePoint(11, 15) controlPoint2:NSMakePoint(13, 14.2)];
    [shield curveToPoint:NSMakePoint(9, 1.5) controlPoint1:NSMakePoint(15.5, 7.5) controlPoint2:NSMakePoint(13, 3.5)];
    [shield curveToPoint:NSMakePoint(3, 14) controlPoint1:NSMakePoint(5, 3.5) controlPoint2:NSMakePoint(2.5, 7.5)];
    [shield curveToPoint:NSMakePoint(9, 16.5) controlPoint1:NSMakePoint(5, 14.2) controlPoint2:NSMakePoint(7, 15)];
    [shield closePath];
    [color set];
    if (state == WGConnected || state == WGQuiet) {
        [shield fill];
        NSBezierPath *tick = [NSBezierPath bezierPath];
        [tick moveToPoint:NSMakePoint(5.8, 9)];
        [tick lineToPoint:NSMakePoint(8.2, 6.5)];
        [tick lineToPoint:NSMakePoint(12.3, 11.4)];
        [tick setLineWidth:1.7];
        [[NSGraphicsContext currentContext] setCompositingOperation:NSCompositeDestinationOut];
        [[NSColor blackColor] set];
        [tick stroke];
    } else {
        [shield setLineWidth:1.3];
        [shield stroke];
        if (state == WGConnecting) {
            int i;
            for (i = 0; i < 3; i++)
                [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(5.1 + 3 * i, 8.1, 1.8, 1.8)] fill];
        }
    }
    [image unlockFocus];
    return image;
}

#define WGDomain @"org.wireguard.mavericks"

BOOL WGShowsMenu(void)
{
    NSUserDefaults *defaults = [NSUserDefaults standardUserDefaults];
    [defaults synchronize];
    id value = [[defaults persistentDomainForName:WGDomain] objectForKey:@"ShowMenu"];
    return value ? [value boolValue] : YES;
}

void WGSetShowsMenu(BOOL show)
{
    NSUserDefaults *defaults = [NSUserDefaults standardUserDefaults];
    [defaults setPersistentDomain:[NSDictionary dictionaryWithObject:[NSNumber numberWithBool:show] forKey:@"ShowMenu"]
                          forName:WGDomain];
    [defaults synchronize];
}

@implementation WGMonitor

- (id)initWithDelegate:(id)delegate
{
    if ((self = [super init])) _delegate = delegate;
    return self;
}

- (void)dealloc
{
    [_info release];
    [_busy release];
    [super dealloc];
}

- (void)setDelegate:(id)delegate { _delegate = delegate; }

- (void)start
{
    if (_timer) return;
    _timer = [[NSTimer timerWithTimeInterval:3 target:self selector:@selector(poll) userInfo:nil repeats:YES] retain];
    [[NSRunLoop currentRunLoop] addTimer:_timer forMode:NSDefaultRunLoopMode];
    [[NSRunLoop currentRunLoop] addTimer:_timer forMode:NSEventTrackingRunLoopMode]; // while a menu is open
    [self poll];
}

- (void)stop
{
    [_timer invalidate];
    [_timer release];
    _timer = nil;
}

- (void)poll
{
    if (_polling || _busy) return;
    _polling = YES;
    [self performSelectorInBackground:@selector(work:) withObject:@"status"];
}

- (void)send:(NSString *)request label:(NSString *)label
{
    if (_busy) return;
    [self setBusy:label];
    [self performSelectorInBackground:@selector(work:) withObject:request];
}

- (void)work:(NSString *)request
{
    NSAutoreleasePool *pool = [[NSAutoreleasePool alloc] init];
    NSDictionary *info = WGAsk(request);
    NSDictionary *result = [NSDictionary dictionaryWithObjectsAndKeys:request, @"request", info, @"info", nil];
    [self performSelectorOnMainThread:@selector(finished:) withObject:result waitUntilDone:NO
                                modes:[NSArray arrayWithObjects:NSDefaultRunLoopMode, NSEventTrackingRunLoopMode,
                                       NSModalPanelRunLoopMode, nil]];
    [pool release];
}

- (void)finished:(NSDictionary *)result
{
    NSDictionary *info = [result objectForKey:@"info"];
    BOOL status = [[result objectForKey:@"request"] isEqual:@"status"];
    if (status) {
        _polling = NO;
        if (_busy) return; // out of date
    } else {
        [_busy release];
        _busy = nil;
    }
    [info retain];
    [_info release];
    _info = info;
    _known = YES;
    [_delegate monitorChanged:self];
    if (!status) {
        NSString *error = info ? [info objectForKey:@"error"] : @"The WireGuard service did not answer.";
        if (error) [_delegate monitor:self failed:error];
    }
}

- (void)setBusy:(NSString *)label
{
    [label retain];
    [_busy release];
    _busy = label;
    [_delegate monitorChanged:self];
}

- (NSString *)busy { return _busy; }
- (NSDictionary *)info { return _info; }
- (WGState)state { return WGStateOf(_info); }
- (BOOL)known { return _known; }

@end
