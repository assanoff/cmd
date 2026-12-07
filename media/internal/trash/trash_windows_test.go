// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package trash

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPutRecycleBin puts a small file into the real Recycle Bin, so it runs
// only when asked to: MEDIA_TEST_TRASH=1 go test ./internal/trash.
func TestPutRecycleBin(t *testing.T) {
	if os.Getenv("MEDIA_TEST_TRASH") == "" {
		t.Skip("puts a file into the Recycle Bin; set MEDIA_TEST_TRASH=1")
	}
	path := filepath.Join(t.TempDir(), "media trash test.txt")
	if err := os.WriteFile(path, []byte("media: a test of the Recycle Bin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Put(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
}
