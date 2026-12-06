// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package ytdlp runs yt-dlp.
//
// YouTube now answers only a client that solves its JavaScript checks, and
// yt-dlp looks for deno to do that unless told of another runtime. Every
// command here tells it of node when node is installed, which is what this
// platform has.
package ytdlp

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrMissing is returned when yt-dlp is not installed.
var ErrMissing = errors.New("yt-dlp is not installed (it is needed for a URL)")

// Command returns yt-dlp ready to run with args.
func Command(args ...string) (*exec.Cmd, error) {
	bin, err := exec.LookPath("yt-dlp")
	if err != nil {
		return nil, ErrMissing
	}
	if node, err := exec.LookPath("node"); err == nil {
		args = append([]string{"--js-runtimes", "node:" + node}, args...)
	}
	return exec.Command(bin, args...), nil
}

// Thumbnail fetches the picture a video page shows for url into dir, as a
// JPEG, and returns its path.
func Thumbnail(url, dir string) (string, error) {
	cmd, err := Command("--skip-download", "--no-playlist", "--write-thumbnail",
		"--convert-thumbnails", "jpg", "-o", filepath.Join(dir, "thumb.%(ext)s"), url)
	if err != nil {
		return "", err
	}
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		lines := strings.Split(strings.TrimSpace(log.String()), "\n")
		return "", fmt.Errorf("yt-dlp: %s", lines[len(lines)-1])
	}
	found, _ := filepath.Glob(filepath.Join(dir, "thumb.*"))
	if len(found) == 0 {
		return "", fmt.Errorf("yt-dlp found no thumbnail at %s", url)
	}
	return found[0], nil
}
