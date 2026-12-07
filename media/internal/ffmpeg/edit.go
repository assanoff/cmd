// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package ffmpeg

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// LeadingSilence returns how long the file at path opens with silence:
// sound quieter than noise ("-40dB") lasting at least shortest. A file that
// opens with sound, or with a shorter pause, returns 0.
//
// Most files open with sound, and say so at a glance: silencedetect names a
// silent run once it has lasted shortest, so one that opens the file shows
// within a little more than that. Only a file that does open with silence is
// listened to further, up to window, and only until the silence ends. A file
// silent for all of the window is an error rather than a cut: whatever it
// is, it is not a pause before the sound.
func LeadingSilence(path, noise string, shortest, window time.Duration) (time.Duration, error) {
	glance := min(shortest+2*time.Second, window)
	end, open, err := silence(path, noise, shortest, glance)
	if err != nil || !open || end > 0 || glance == window {
		return end, err
	}
	end, open, err = silence(path, noise, shortest, window)
	if err == nil && open && end == 0 {
		err = fmt.Errorf("silent for all of its first %v", window)
	}
	return end, err
}

// silence listens to the first window of path, and reports whether it opens
// with a silent run and where that run ends, 0 when not within the window.
// ffmpeg is stopped as soon as the answer is known.
func silence(path, noise string, shortest, window time.Duration,
) (end time.Duration, open bool, err error) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return 0, false, ErrMissing
	}
	cmd := exec.Command("ffmpeg", "-hide_banner", "-nostats",
		"-t", secs(window), "-i", path,
		"-af", fmt.Sprintf("silencedetect=n=%s:d=%s", noise, secs(shortest)),
		"-f", "null", "-")
	log, err := cmd.StderrPipe()
	if err != nil {
		return 0, false, err
	}
	if err := cmd.Start(); err != nil {
		return 0, false, err
	}
	// silencedetect reports each silent run as it starts and as it ends. Only
	// a run that starts at the very beginning is leading silence: a pause
	// further on is part of the recording, and cutting there would lose the
	// opening.
	var last string
	known := false
	sc := bufio.NewScanner(log)
	for !known && sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) != "" {
			last = line
		}
		if v, ok := field(line, "silence_start:"); ok {
			known = v > 0.05
			open = !known
		}
		if v, ok := field(line, "silence_end:"); ok && open {
			end, known = time.Duration(v*float64(time.Second)), true
		}
	}
	if known {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return end, open, nil
	}
	if err := cmd.Wait(); err != nil {
		return 0, false, fmt.Errorf("ffmpeg: %s", strings.TrimSpace(last))
	}
	return 0, open, nil
}

// field reads the number after name in a line of ffmpeg's log, such as
// "[silencedetect @ 0x1] silence_end: 1.234 | silence_duration: 1.234".
func field(line, name string) (float64, bool) {
	_, rest, ok := strings.Cut(line, name)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.Fields(rest + " x")[0], 64)
	return v, err == nil
}

// Cut writes src from the offset from onwards into dest, stream-copied. The
// cut lands on the frame boundary nearest the offset, some 26 ms apart in
// an MP3, rather than exactly on it.
func Cut(src, dest string, from time.Duration) error {
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-ss", secs(from), "-i", src, "-c", "copy",
	}
	_, err := run("ffmpeg", append(args, tail(dest)...)...)
	return err
}

// ToMP3 writes the sound of src, a video or any other file ffmpeg reads,
// into dest as an MP3 of VBR quality 2, about 190 kbit/s: as good as the
// sound of a video gets, at a third of the size of a lossless copy.
func ToMP3(src, dest string) error {
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-i", src, "-vn", "-c:a", "libmp3lame", "-q:a", "2",
	}
	_, err := run("ffmpeg", append(args, tail(dest)...)...)
	return err
}

// Square writes a size×size picture of src into dest: src scaled until its
// short side is size, and its middle taken. Scaling to size×size outright
// would squash a 16:9 frame; podcast players want a square, and crop
// anything else somewhere unhelpful.
//
// src is a picture, or a video with at naming the moment to take the frame
// from. A video shorter than at gives its first frame instead.
func Square(src, dest string, size int, at string) error {
	filter := fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d",
		size, size, size, size)
	square := func(seek []string) error {
		args := append([]string{"-hide_banner", "-loglevel", "error", "-y"}, seek...)
		args = append(args, "-i", src, "-vf", filter, "-frames:v", "1", "-q:v", "2", dest)
		_, err := run("ffmpeg", args...)
		return err
	}
	if at != "" {
		// -ss before -i seeks to the keyframe before the moment: fast, and
		// close enough for a still.
		err := square([]string{"-ss", at})
		if fi, statErr := os.Stat(dest); err == nil && statErr == nil && fi.Size() > 0 {
			return nil
		}
	}
	err := square(nil)
	// An MP3 without a cover has no picture at all, and ffmpeg says so in
	// its own words.
	if err != nil && strings.Contains(err.Error(), "does not contain any stream") {
		return fmt.Errorf("%s has no picture to take", filepath.Base(src))
	}
	return err
}

// tail is how every result ends: ID3v2.3 for an MP3, the version Apple's
// players read, and the path.
func tail(dest string) []string {
	if strings.EqualFold(filepath.Ext(dest), ".mp3") {
		return []string{"-id3v2_version", "3", dest}
	}
	return []string{dest}
}

func secs(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}
