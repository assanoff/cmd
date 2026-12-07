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
	"encoding/json"
	"errors"
	"fmt"
	"os"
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

// Fetch is a download: what to take of the videos at URLs, and where to put
// it.
type Fetch struct {
	URLs  []string
	Dir   string
	Video bool   // the video, as MP4; otherwise its sound, as MP3
	Lang  string // the language of the audio track to take, where there are several
	Again bool   // download again what Dir's archive lists as downloaded
	Extra []string

	// Info has yt-dlp write each video's metadata beside it, NAME.info.json,
	// and a playlist's into Dir as .playlist.info.json; Thumbnail does the
	// same with the pictures, NAME.jpg and .playlist-picture.jpg.
	Info, Thumbnail bool
}

// Playlist is the name, without an extension, that a playlist's own
// metadata gets in Dir, and PlaylistPicture its picture's. Hidden, they stay
// out of what reads the directory for media. The picture's name is not the
// metadata's: yt-dlp fetches it on every run, and the name it takes once made
// a cover would be written over every time.
const (
	Playlist        = ".playlist"
	PlaylistPicture = ".playlist-picture"
)

// Archive is the file in which yt-dlp lists what it has downloaded into Dir,
// and skips it the next time without asking the site. Sound and video keep
// lists of their own: a playlist whose sound is in a directory still has its
// videos to fetch there.
func (f Fetch) Archive() string {
	if f.Video {
		return filepath.Join(f.Dir, ".fetched-video")
	}
	return filepath.Join(f.Dir, ".fetched-audio")
}

// A download is named by its title, behind its place in a playlist:
// "007. Title", so that the order of the names is the playlist's.
const (
	place = "%(playlist_index&{:03d}. |)s"
	name  = place + "%(title)s"
)

// Args are yt-dlp's arguments for f. yt-dlp then prints the path of each
// file it puts in place on standard output, and nothing else there.
//
// The sound becomes an MP3 of VBR quality 2, as the audio command writes,
// resampled to 44.1 kHz: a playlist's tracks then share a format, and mix
// joins them by stream copy. A video is an MP4 of up to 1080p, in H.264 and
// AAC where the site has them: YouTube's best is often AV1 or VP9 and Opus,
// which a good many players and phones do not play.
func (f Fetch) Args() []string {
	args := f.common()
	args = append(args, "-o", name+".%(ext)s", "--print", "after_move:filepath",
		"--embed-metadata",
		// The artist only where the site knows it: yt-dlp would otherwise tag
		// every track with the name of the channel that uploaded it.
		"--parse-metadata", "%(artist|)s:(?P<meta_artist>.*)")
	lang := ""
	if f.Lang != "" {
		lang = "[language^=" + f.Lang + "]"
	}
	if f.Video {
		args = append(args, "-f", "bv*+ba"+lang+"/bv*+ba/b",
			"-S", "vcodec:h264,res:1080,acodec:aac", "--merge-output-format", "mp4")
	} else {
		args = append(args, "-f", "ba"+lang+"/ba/b",
			"-x", "--audio-format", "mp3", "--audio-quality", "2",
			"--postprocessor-args", "ExtractAudio:-ar 44100")
	}
	if f.Info {
		args = append(args, "--write-info-json", "-o", "pl_infojson:"+Playlist)
	}
	if f.Thumbnail {
		args = append(args, "--write-thumbnail", "--convert-thumbnails", "jpg",
			"-o", "pl_thumbnail:"+PlaylistPicture)
	}
	if f.Again {
		args = append(args, "--force-overwrites")
	}
	return f.urls(args)
}

// Info is what a video's or a playlist's .info.json says of it.
type Info struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	URL         string `json:"webpage_url"`
	Chapters    []struct {
		Start float64 `json:"start_time"`
		Title string  `json:"title"`
	} `json:"chapters"`
}

// ReadInfo reads the .info.json at path.
func ReadInfo(path string) (Info, error) {
	var in Info
	b, err := os.ReadFile(path)
	if err != nil {
		return in, err
	}
	if err := json.Unmarshal(b, &in); err != nil {
		return in, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return in, nil
}

// ListArgs are yt-dlp's arguments to print the name of each file f would
// download, but for its extension, without downloading anything: a
// playlist's entries are listed as the playlist names them, without a
// request for each.
func (f Fetch) ListArgs() []string {
	args := append(f.common(), "--simulate", "--flat-playlist",
		// S cleans the title as the download's name is cleaned.
		"--print", place+"%(title)S")
	return f.urls(args)
}

// common are the arguments of every run. A URL of a video inside a playlist
// means that video: the whole playlist takes its own URL. The output is
// UTF-8, which a pipe on Windows otherwise gets in the code page of the
// console, with every letter outside it lost.
func (f Fetch) common() []string {
	args := []string{"--encoding", "utf-8", "--no-playlist", "-P", f.Dir}
	if !f.Again {
		args = append(args, "--download-archive", f.Archive())
	}
	return args
}

// urls ends args with the extra arguments and the URLs, after a "--" that
// keeps a URL from being read as an option.
func (f Fetch) urls(args []string) []string {
	args = append(args, f.Extra...)
	return append(append(args, "--"), f.URLs...)
}
