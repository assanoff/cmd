// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package trash

import (
	"fmt"
	"os"
	"path/filepath"
)

// put moves path into ~/.Trash. A file on another volume cannot be moved
// there, and is left where it is with an error.
func put(path string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".Trash")
	if err := os.Rename(path, filepath.Join(dir, free(dir, filepath.Base(path)))); err != nil {
		return fmt.Errorf("cannot move %s to the Trash: %w", path, err)
	}
	return nil
}
