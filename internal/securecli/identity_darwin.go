//go:build darwin && cgo

package securecli

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation -lbsm
#include <Security/Security.h>
#include <bsm/libbsm.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <unistd.h>
#include <string.h>

// The helper authenticates its parent via the socketpair's kernel-supplied
// audit token. The CLI checks its own still-unreaped child before sending data.
static int runningHash(int fd, int pid, unsigned char *out) {
    audit_token_t token;
    CFTypeRef value;
    CFStringRef key;
    if(fd>=0) {
        socklen_t len=sizeof(token);
        if(getsockopt(fd,SOL_LOCAL,LOCAL_PEERTOKEN,&token,&len) ||
           len!=sizeof(token) || audit_token_to_pid(token)!=getppid() ||
           getppid()<=1 || audit_token_to_euid(token)!=geteuid()) return 0;
        key=kSecGuestAttributeAudit;
        value=CFDataCreate(NULL,(const UInt8 *)&token,len);
    } else {
        key=kSecGuestAttributePid;
        value=CFNumberCreate(NULL,kCFNumberIntType,&pid);
    }
    if(!value) return 0;
    const void *keys[]={key}, *values[]={value};
    CFDictionaryRef attrs=CFDictionaryCreate(NULL,keys,values,1,&kCFTypeDictionaryKeyCallBacks,&kCFTypeDictionaryValueCallBacks);
    CFRelease(value);
    if(!attrs) return 0;
    SecCodeRef code=NULL;
    OSStatus rc=SecCodeCopyGuestWithAttributes(NULL,attrs,0,&code);
    CFRelease(attrs);
    if(rc) return 0;
    CFDictionaryRef info=NULL;
    rc=SecCodeCheckValidity(code,kSecCSStrictValidate,NULL);
    if(!rc) rc=SecCodeCopySigningInformation(code,kSecCSSigningInformation,&info);
    int ok=0;
    if(!rc && info) {
        CFDataRef hash=CFDictionaryGetValue(info,kSecCodeInfoUnique);
        if(hash && CFGetTypeID(hash)==CFDataGetTypeID() && CFDataGetLength(hash)==20) {
            memcpy(out,CFDataGetBytePtr(hash),20);
            ok=1;
        }
        CFRelease(info);
    }
    CFRelease(code);
    return ok;
}
*/
import "C"

import (
	"encoding/hex"
	"os"
	"runtime"
)

func (p Proof) authentic(fd, pid int) bool {
	var hash [20]C.uchar
	if C.runningHash(C.int(fd), C.int(pid), &hash[0]) != 1 {
		return false
	}
	var raw [20]byte
	for i, v := range hash {
		raw[i] = byte(v)
	}
	return hex.EncodeToString(raw[:]) == p.Manifest.CDHash
}
func (p Proof) CheckChild(pid int) bool { return pid > 1 && p.authentic(-1, pid) }
func (p Proof) CheckParent(socket *os.File) Admission {
	ok := p.Verify(CLI, runtime.GOARCH, "") == nil && p.authentic(int(socket.Fd()), 0)
	runtime.KeepAlive(socket)
	return Admission{verified: ok}
}
