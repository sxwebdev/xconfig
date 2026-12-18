//go:build darwin && cgo

package xconfiglocal

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Security -framework CoreFoundation -framework LocalAuthentication -framework Foundation
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

extern int xcAuthorize(const char *scope);

static OSStatus xcItem(int protected, int op, const char *name, void *key) {
 const char *service = protected ? "com.sxwebdev.xconfig.v2" : "com.sxwebdev.xconfig.v1";
 if(op==1) {
   // Do not let macOS offer to reset the login keychain when a launcher
   // overrides HOME or the default keychain is unavailable.
   SecKeychainRef dest=NULL;
   OSStatus rc=SecKeychainCopyDefault(&dest);
   if(rc!=errSecSuccess || !dest) return errSecNoDefaultKeychain;
   SecKeychainStatus state=0;
   rc=SecKeychainGetStatus(dest,&state);
   if(rc==errSecSuccess) rc=SecKeychainAddGenericPassword(dest,strlen(service),service,strlen(name),name,32,key,NULL);
   CFRelease(dest);
   return rc;
 }
 SecKeychainItemRef item=NULL;
 UInt32 size=0;
 void *data=NULL;
 OSStatus status=SecKeychainFindGenericPassword(NULL,strlen(service),service,strlen(name),name,op==2 ? NULL : &size,op==2 ? NULL : &data,&item);
 if(status==0) {
   if(op==2) status=SecKeychainItemDelete(item);
   else if(size!=32) status=errSecDecode;
   else memcpy(key,data,32);
 }
 if(data) SecKeychainItemFreeContent(NULL,data);
 if(item) CFRelease(item);
 return status;
}
*/
import "C"

import (
	"context"
	"unsafe"
)

func (r systemRing) authorize(ctx context.Context, scope string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := C.CString(scope)
	defer C.free(unsafe.Pointer(s))
	if C.xcAuthorize(s) == 0 {
		return ErrAccessDenied
	}
	return ctx.Err()
}

func (r systemRing) item(ctx context.Context, op int, id string, key []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s := C.CString(id)
	defer C.free(unsafe.Pointer(s))
	var ptr unsafe.Pointer
	if key != nil {
		if len(key) != 32 {
			return ErrInvalidValue
		}
		ptr = unsafe.Pointer(&key[0])
	}
	var protected C.int
	if r.protected {
		protected = 1
	}
	switch C.xcItem(protected, C.int(op), s, ptr) {
	case 0:
		return nil
	case C.errSecItemNotFound:
		return errItemMissing
	case C.errSecUserCanceled, C.errSecAuthFailed, C.errSecInteractionNotAllowed:
		return ErrAccessDenied
	default:
		return ErrKeyUnavailable
	}
}

func (r systemRing) add(ctx context.Context, id string, key []byte) error {
	return r.item(ctx, 1, id, key)
}

func (r systemRing) remove(ctx context.Context, id string) error { return r.item(ctx, 2, id, nil) }

func (r systemRing) load(ctx context.Context, id string) ([]byte, error) {
	key := make([]byte, 32)
	return key, r.item(ctx, 0, id, key)
}
