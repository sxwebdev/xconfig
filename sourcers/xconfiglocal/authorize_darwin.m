//go:build darwin && cgo

#import <LocalAuthentication/LocalAuthentication.h>

// A separate user presence check for each session. The login keychain
// independently checks the executable's ACL when we retrieve the key.
int xcAuthorize(const char *scope) {
    @autoreleasepool {
        LAContext *context = [[LAContext alloc] init];
        dispatch_semaphore_t done = dispatch_semaphore_create(0);
        __block BOOL accepted = NO;
        NSString *reason = [NSString stringWithFormat:@"Unlock xconfig profile %s", scope];
        [context evaluatePolicy:LAPolicyDeviceOwnerAuthentication
               localizedReason:reason
                         reply:^(BOOL success, NSError *error) {
                             accepted = success;
                             dispatch_semaphore_signal(done);
                         }];
        long timeout = dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, 90 * NSEC_PER_SEC));
        [context invalidate];
        [context release];
        if (timeout == 0) dispatch_release(done);
        return timeout == 0 && accepted;
    }
}
