// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

//go:build !windows

package trash

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// free returns a name in dir like base that no file there has yet: "a.mp4",
// then "a 2.mp4", "a 3.mp4".
func free(dir, base string) string {
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	name := base
	for i := 2; ; i++ {
		if _, err := os.Lstat(filepath.Join(dir, name)); os.IsNotExist(err) {
			return name
		}
		name = fmt.Sprintf("%s %d%s", stem, i, ext)
	}
}
