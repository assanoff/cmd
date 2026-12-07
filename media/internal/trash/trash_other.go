// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

//go:build !windows && !darwin

package trash

import (
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// put hands path to gio, which knows the trash of every mounted disk, and
// where there is none moves it into the home trash the freedesktop.org
// specification describes: the file into files/, a note of where it came
// from into info/, which is what lets a file manager restore it.
func put(path string) error {
	if gio, err := exec.LookPath("gio"); err == nil {
		out, err := exec.Command(gio, "trash", "--", path).CombinedOutput()
		if err == nil {
			return nil
		}
		return fmt.Errorf("gio trash %s: %s", path, strings.TrimSpace(string(out)))
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		data = filepath.Join(home, ".local", "share")
	}
	files := filepath.Join(data, "Trash", "files")
	info := filepath.Join(data, "Trash", "info")
	for _, dir := range []string{files, info} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	name := free(files, filepath.Base(path))
	note := filepath.Join(info, name+".trashinfo")
	body := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n",
		(&url.URL{Path: path}).EscapedPath(), time.Now().Format("2006-01-02T15:04:05"))
	if err := os.WriteFile(note, []byte(body), 0o600); err != nil {
		return err
	}
	if err := os.Rename(path, filepath.Join(files, name)); err != nil {
		_ = os.Remove(note)
		return fmt.Errorf("cannot move %s to the trash: %w", path, err)
	}
	return nil
}
