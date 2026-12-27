//go:build darwin && !devmock

#import <AppKit/AppKit.h>
#include "successor_darwin.h"

// Called by the handoff goroutine. AppKit delivers the completion on a
// concurrent queue, leaving the main thread free to run both windows.
void *typhonLaunchSuccessor(const char *options, int *pid, char **message) {
    @autoreleasepool {
        NSData *data = [NSData dataWithBytes:options length:strlen(options)];
        NSDictionary *spec = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        NSString *bundle = spec[@"Bundle"];
        NSString *exe = spec[@"Executable"];
        NSString *info = [bundle stringByAppendingPathComponent:@"Contents/Info.plist"];
        // NSBundle may still describe the old version at the same path.
        NSDictionary *plist = [NSDictionary dictionaryWithContentsOfURL:[NSURL fileURLWithPath:info] error:nil];
        NSString *name = plist[@"CFBundleExecutable"];
        NSString *expected = [bundle stringByAppendingPathComponent:@"Contents/MacOS"];
        if (![name isKindOfClass:NSString.class] || ![name isEqual:exe.lastPathComponent] ||
                ![exe.stringByDeletingLastPathComponent isEqual:expected] ||
                ![NSFileManager.defaultManager isExecutableFileAtPath:exe]) {
            *message = strdup("the bundle does not declare the expected executable");
            return NULL;
        }

        NSWorkspaceOpenConfiguration *config = NSWorkspaceOpenConfiguration.configuration;
        config.createsNewApplicationInstance = YES;
        config.activates = NO;
        config.addsToRecentItems = NO;
        config.promptsUserIfNeeded = NO;
        config.arguments = spec[@"Arguments"];
        config.environment = spec[@"Environment"];

        dispatch_semaphore_t ready = dispatch_semaphore_create(0);
        NSObject *lock = [NSObject new];
        __block NSRunningApplication *successor = nil;
        __block NSString *failure = nil;
        __block BOOL abandoned = NO;
        NSURL *url = [NSURL fileURLWithPath:bundle isDirectory:YES];
        [NSWorkspace.sharedWorkspace openApplicationAtURL:url configuration:config
            completionHandler:^(NSRunningApplication *app, NSError *error) {
                @synchronized (lock) {
                    if (app == nil) {
                        failure = [NSString stringWithFormat:@"%@ %ld", error.domain, (long)error.code];
                    } else if (app.processIdentifier <= 1 || app.processIdentifier == getpid() ||
                               ![app.executableURL.URLByResolvingSymlinksInPath.path
                                   isEqual:exe.stringByResolvingSymlinksInPath]) {
                        failure = @"the system returned a different application";
                    } else if (abandoned) {
                        // A late launch must not survive the rollback.
                        [app forceTerminate];
                    } else {
                        successor = app;
                    }
                }
                dispatch_semaphore_signal(ready);
            }];

        dispatch_semaphore_wait(ready, dispatch_time(DISPATCH_TIME_NOW, 15 * NSEC_PER_SEC));
        @synchronized (lock) {
            if (successor == nil) {
                abandoned = YES;
                *message = strdup((failure ?: @"macOS did not finish launching the application").UTF8String);
                return NULL;
            }
            *pid = successor.processIdentifier;
            return (__bridge_retained void *)successor;
        }
    }
}

int typhonSuccessorExited(void *handle) {
    @autoreleasepool {
        NSRunningApplication *app = (__bridge NSRunningApplication *)handle;
        return app.terminated || (kill(app.processIdentifier, 0) < 0 && errno == ESRCH);
    }
}

int typhonStopSuccessor(void *handle) {
    @autoreleasepool {
        NSRunningApplication *app = (__bridge NSRunningApplication *)handle;
        return app.terminated || [app forceTerminate] || app.terminated;
    }
}

void typhonReleaseSuccessor(void *handle) {
    @autoreleasepool {
        CFBridgingRelease(handle);
    }
}
