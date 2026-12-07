// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package trash moves files into the trash of the desktop, where they can
// be had back until it is emptied: the Recycle Bin on Windows, the Trash on
// macOS, and the freedesktop.org trash elsewhere.
package trash

import (
	"os"
	"path/filepath"
)

// Put moves the file at path into the trash.
func Put(path string) error {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(abs); err != nil {
		return err
	}
	return put(abs)
}
