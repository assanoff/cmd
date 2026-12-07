// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package trash

import (
	"fmt"
	"syscall"
	"unsafe"
)

var shFileOperation = syscall.NewLazyDLL("shell32.dll").NewProc("SHFileOperationW")

// The SHFileOperation flags used here.
const (
	foDelete           = 0x0003
	fofSilent          = 0x0004 // no progress window
	fofNoConfirmation  = 0x0010
	fofAllowUndo       = 0x0040 // into the Recycle Bin rather than gone
	fofNoErrorUI       = 0x0400
	fofWantNukeWarning = 0x4000 // ask before deleting outright what cannot be recycled
)

// shFileOpStruct is SHFILEOPSTRUCTW.
type shFileOpStruct struct {
	hwnd                  uintptr
	wFunc                 uint32
	pFrom                 *uint16
	pTo                   *uint16
	fFlags                uint16
	fAnyOperationsAborted int32
	hNameMappings         uintptr
	lpszProgressTitle     *uint16
}

// put recycles path through the shell, as Explorer's Delete does. A drive
// with no Recycle Bin, a network share or a stick, would have the file
// deleted outright: Windows asks first.
func put(path string) error {
	from, err := syscall.UTF16FromString(path)
	if err != nil {
		return err
	}
	// pFrom is a list: each name ends with a NUL, and the list with another.
	from = append(from, 0)
	op := shFileOpStruct{
		wFunc: foDelete,
		pFrom: &from[0],
		fFlags: fofAllowUndo | fofNoConfirmation | fofSilent | fofNoErrorUI |
			fofWantNukeWarning,
	}
	if r, _, _ := shFileOperation.Call(uintptr(unsafe.Pointer(&op))); r != 0 {
		return fmt.Errorf("cannot move %s to the Recycle Bin (error %#x)", path, r)
	}
	if op.fAnyOperationsAborted != 0 {
		return fmt.Errorf("moving %s to the Recycle Bin was cancelled", path)
	}
	return nil
}
