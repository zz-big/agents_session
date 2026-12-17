package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

static char *moveToTrash(const char *path) {
	@autoreleasepool {
		NSError *error = nil;
		NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
		if ([[NSFileManager defaultManager] trashItemAtURL:url resultingItemURL:nil error:&error]) {
			return NULL;
		}
		return strdup(error.localizedDescription.UTF8String ?: "unknown error");
	}
}
*/
import "C"

import (
	"fmt"
	"unsafe"
)

func moveToTrash(path string) error {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	message := C.moveToTrash(cPath)
	if message == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(message))
	return fmt.Errorf("move to trash: %s", C.GoString(message))
}
