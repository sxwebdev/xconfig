//go:build darwin && cgo

package xconfiglocal

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Security -framework CoreFoundation -framework LocalAuthentication -framework Foundation
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

extern int xcAuthorize(const char *scope);

static OSStatus xcItem(int op, const char *name, void *key) {
 const char *service = "com.sxwebdev.xconfig.v1";
 if(op==1) return SecKeychainAddGenericPassword(NULL,strlen(service),service,strlen(name),name,32,key,NULL);
 SecKeychainItemRef item=NULL;
 UInt32 size=0;
 void *data=NULL;
 OSStatus status=SecKeychainFindGenericPassword(NULL,strlen(service),service,strlen(name),name,&size,&data,&item);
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

func (systemRing) authorize(ctx context.Context, scope string) error {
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
func item(ctx context.Context, op int, id string, key []byte) error {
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
	switch C.xcItem(C.int(op), s, ptr) {
	case 0:
		return nil
	case C.errSecUserCanceled, C.errSecAuthFailed, C.errSecInteractionNotAllowed:
		return ErrAccessDenied
	default:
		return ErrKeyUnavailable
	}
}
func (systemRing) add(ctx context.Context, id string, key []byte) error { return item(ctx, 1, id, key) }
func (systemRing) remove(ctx context.Context, id string) error          { return item(ctx, 2, id, nil) }
func (systemRing) load(ctx context.Context, id string) ([]byte, error) {
	key := make([]byte, 32)
	return key, item(ctx, 0, id, key)
}
