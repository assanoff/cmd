// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestMain lets the test binary stand in for media and ai: copied under
// their names into a directory alone on PATH, it acts as fakeTool says.
func TestMain(m *testing.M) {
	if log := os.Getenv("FM_FAKE_TOOL"); log != "" {
		os.Exit(fakeTool(log, stem(filepath.Base(os.Args[0])), os.Args[1:]))
	}
	os.Exit(m.Run())
}

// fakeTool logs each call as a line, "name arg|arg|...", and for media
// writes what the real one would, by a few fixed names.
func fakeTool(log, name string, args []string) int {
	f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return 9
	}
	_, _ = fmt.Fprintf(f, "%s %s\n", name, strings.Join(args, "|"))
	_ = f.Close()
	if name != "media" || slices.Contains(args, "-n") {
		return 0
	}
	value := func(flag string) string {
		if i := slices.Index(args, flag); i >= 0 && i+1 < len(args) {
			return args[i+1]
		}
		return ""
	}
	force := slices.Contains(args, "-f")
	last := args[len(args)-1]
	write := func(path, body string) {
		if err == nil {
			err = os.WriteFile(path, []byte(body), 0o644)
		}
	}
	switch args[0] {
	case "fetch":
		dir := value("-d")
		err = os.MkdirAll(dir, 0o755)
		names := []string{"Clip"}
		if strings.Contains(last, "list=") {
			names = []string{"001. One", "002. Two"}
			write(filepath.Join(dir, ".playlist.pl"),
				"The List\n\nAll of it.\n\nhttps://example.com/p\n")
			write(filepath.Join(dir, ".playlist.jpg"), "cover")
		}
		for _, n := range names {
			path := filepath.Join(dir, n)
			if exists(path+".mp3") && !force {
				continue
			}
			write(path+".mp3", string(fakeMP3()))
			write(path+".pl", strings.TrimPrefix(n, "001. ")+"\n\nAbout it.\n")
			write(path+".jpg", "picture")
			fmt.Println(path + ".mp3")
		}
	case "mix":
		out := value("-o")
		if exists(out) && !force {
			return 0
		}
		write(out, string(fakeMP3()))
		write(stem(out)+".pl", value("--title")+"\n\n"+value("--description")+"\n")
		fmt.Println(out)
		fmt.Println(stem(out) + ".pl")
	case "audio":
		out := value("-o")
		if exists(out) && !force {
			return 0
		}
		write(out, string(fakeMP3()))
		fmt.Println(out)
	}
	if err != nil || strings.Contains(last, "fail") {
		return 1
	}
	return 0
}

// fakeTools puts media and ai first and alone on PATH and returns the file
// they log their calls to.
func fakeTools(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	for _, name := range []string{"media", "ai"} {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		copyTo(t, self, filepath.Join(bin, name))
	}
	log := filepath.Join(t.TempDir(), "calls")
	t.Setenv("FM_FAKE_TOOL", log)
	t.Setenv("PATH", bin)
	return log
}

func copyTo(t *testing.T, src, dest string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// runAdd runs fm add as the command line has it and returns what it printed
// on standard output.
func runAdd(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := addCommand()
	if err := cmd.flags.Parse(args); err != nil {
		t.Fatal(err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	err = cmd.run(context.Background(), cmd.flags.Args())
	os.Stdout = stdout
	_ = w.Close()
	return <-done, err
}

func calls(t *testing.T, log string) string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A video becomes an episode with its .pl and cover; a show made for it gets
// its fm.conf, and nothing is transcribed without -hear.
func TestAddVideo(t *testing.T) {
	log := fakeTools(t)
	show := filepath.Join(t.TempDir(), "new")

	out, err := runAdd(t, "-q", "-d", show, "https://example.com/v")
	want := filepath.Join(show, "Clip.mp3")
	if err != nil || out != want+"\n" {
		t.Fatalf("printed %q, %v; want %s", out, err, want)
	}
	for _, f := range []string{"Clip.pl", "Clip.jpg", "fm.conf"} {
		if !exists(filepath.Join(show, f)) {
			t.Errorf("no %s", f)
		}
	}
	got := calls(t, log)
	if !strings.Contains(got, "media fetch|-q|--pl|--cover|-d|"+show+"|https://example.com/v\n") ||
		strings.Contains(got, "ai ") {
		t.Errorf("calls:\n%s", got)
	}

	// A second run adds nothing, and the fm.conf, the user's now, stays.
	conf := filepath.Join(show, "fm.conf")
	if err := os.WriteFile(conf, []byte("TITLE=Mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := runAdd(t, "-q", "-d", show, "https://example.com/v"); err != nil || out != "" {
		t.Errorf("again: printed %q, %v", out, err)
	}
	if readText(t, conf) != "TITLE=Mine\n" {
		t.Error("fm.conf was written over")
	}
}

// -title names the episode: its files and the first line of its .pl.
func TestAddTitle(t *testing.T) {
	fakeTools(t)
	show := t.TempDir()
	out, err := runAdd(t, "-q", "-d", show, "-title", "Part 1: the Start?", "https://example.com/v")
	want := filepath.Join(show, "Part 1 the Start.mp3")
	if err != nil || out != want+"\n" {
		t.Fatalf("printed %q, %v; want %s", out, err, want)
	}
	if got := readText(t, stem(want)+".pl"); got != "Part 1: the Start?\n\nAbout it.\n" {
		t.Errorf(".pl: %q", got)
	}
	if !exists(stem(want)+".jpg") || exists(filepath.Join(show, "Clip.mp3")) {
		t.Error("the files were not all renamed")
	}

	// One title cannot name a playlist's episodes: they keep their names.
	_, err = runAdd(t, "-q", "-d", show, "-title", "X", "https://example.com/p?list=PL1")
	if !errors.As(err, new(usageError)) || !exists(filepath.Join(show, "001. One.mp3")) {
		t.Errorf("-title on a playlist: %v", err)
	}
	if _, err := runAdd(t, "-d", show, "-title", "X", "a.mp3", "b.mp3"); !errors.As(err, new(usageError)) {
		t.Errorf("-title on two operands: %v", err)
	}

	// A file from the disk takes the name at once, and its .pl the title; a
	// second run finds it there.
	video := filepath.Join(t.TempDir(), "talk.mkv")
	mustWrite(t, video, []byte("video"))
	for _, want := range []string{filepath.Join(show, "Day 1.mp3") + "\n", ""} {
		out, err := runAdd(t, "-q", "-d", show, "-title", "Day: 1", video)
		if err != nil || out != want {
			t.Errorf("a file: printed %q, %v; want %q", out, err, want)
		}
	}
	if got := readText(t, filepath.Join(show, "Day 1.pl")); got != "Day: 1\n" {
		t.Errorf("its .pl: %q", got)
	}
}

// -mix keeps the tracks in .tracks and joins them into one episode with the
// playlist's title, description and cover; a second run joins nothing new.
func TestAddMix(t *testing.T) {
	log := fakeTools(t)
	show := t.TempDir()
	u := "https://example.com/playlist?list=PL1"
	out, err := runAdd(t, "-q", "-d", show, "-mix", u)
	ep := filepath.Join(show, "The List.mp3")
	if err != nil || out != ep+"\n" {
		t.Fatalf("printed %q, %v; want %s", out, err, ep)
	}
	tracks := filepath.Join(show, ".tracks", "PL1")
	want := "media mix|-q|--title|The List|-o|" + ep +
		"|--description|All of it.\n\nhttps://example.com/p|--cover|" +
		filepath.Join(tracks, ".playlist.jpg") + "|" + tracks + "\n"
	if got := calls(t, log); !strings.Contains(got, want) {
		t.Errorf("no %q in\n%s", want, got)
	}
	if readText(t, stem(ep)+".jpg") != "cover" || !exists(filepath.Join(tracks, "002. Two.mp3")) {
		t.Error("no cover beside the episode, or no tracks in .tracks")
	}
	if out, err := runAdd(t, "-q", "-d", show, "-mix", u); err != nil || out != "" {
		t.Errorf("again: printed %q, %v", out, err)
	}
	if _, err := runAdd(t, "-d", show, "-mix", "set.mp3"); !errors.As(err, new(usageError)) {
		t.Errorf("-mix on a file: %v", err)
	}
}

// A video the site no longer has fails the download, not the mix.
func TestAddMixFailed(t *testing.T) {
	fakeTools(t)
	show := t.TempDir()
	out, err := runAdd(t, "-q", "-d", show, "-mix", "https://example.com/p?list=PL1&x=fail")
	if err == nil || out != filepath.Join(show, "The List.mp3")+"\n" {
		t.Errorf("printed %q, %v", out, err)
	}
}

// An MP3 is copied with what lies beside it; anything else goes through
// media audio and brings the same along.
func TestAddFiles(t *testing.T) {
	log := fakeTools(t)
	src, show := t.TempDir(), t.TempDir()
	mustWrite(t, filepath.Join(src, "set.mp3"), fakeMP3())
	mustWrite(t, filepath.Join(src, "set.pl"), []byte("Set\n"))
	mustWrite(t, filepath.Join(src, "talk.mkv"), []byte("video"))
	mustWrite(t, filepath.Join(src, "talk.srt"), []byte("1\n"))

	out, err := runAdd(t, "-q", "-d", show, filepath.Join(src, "set.mp3"), filepath.Join(src, "talk.mkv"))
	want := filepath.Join(show, "set.mp3") + "\n" + filepath.Join(show, "talk.mp3") + "\n"
	if err != nil || out != want {
		t.Fatalf("printed %q, %v; want %q", out, err, want)
	}
	for _, f := range []string{"set.pl", "talk.srt"} {
		if !exists(filepath.Join(show, f)) {
			t.Errorf("%s was not brought along", f)
		}
	}
	if got := calls(t, log); !strings.Contains(got, "media audio|-q|-o|"+filepath.Join(show, "talk.mp3")+"|") {
		t.Errorf("calls:\n%s", got)
	}
	// There already: left alone.
	if out, err := runAdd(t, "-q", "-d", show, filepath.Join(src, "set.mp3")); err != nil || out != "" {
		t.Errorf("again: printed %q, %v", out, err)
	}
	if _, err := runAdd(t, "-d", show, src); !errors.As(err, new(usageError)) {
		t.Errorf("a directory: %v", err)
	}
}

// -hear transcribes the new episodes in the language of the show: one
// into its .srt by name, as ai hear prints a file alone otherwise, several
// as a batch, each beside its own. One that came with its transcript has it.
func TestAddHear(t *testing.T) {
	log := fakeTools(t)
	show := t.TempDir()
	mustWrite(t, filepath.Join(show, "fm.conf"), []byte("LANGUAGE=ru-ru\n"))
	if _, err := runAdd(t, "-q", "-d", show, "-hear", "https://example.com/v"); err != nil {
		t.Fatal(err)
	}
	one := filepath.Join(show, "Clip")
	if _, err := runAdd(t, "-q", "-d", show, "-hear", "https://example.com/p?list=PL1"); err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	mustWrite(t, filepath.Join(src, "set.mp3"), fakeMP3())
	mustWrite(t, filepath.Join(src, "set.srt"), []byte("1\n"))
	if _, err := runAdd(t, "-q", "-d", show, "-hear", filepath.Join(src, "set.mp3")); err != nil {
		t.Fatal(err)
	}
	got := calls(t, log)
	for _, want := range []string{
		"ai hear|-l|ru|-o|" + one + ".srt|-q|" + one + ".mp3\n",
		"ai hear|-l|ru|-q|" + filepath.Join(show, "001. One.mp3") + "|" +
			filepath.Join(show, "002. Two.mp3") + "\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	if n := strings.Count(got, "ai hear|"); n != 2 {
		t.Errorf("ai hear ran %d times, want 2:\n%s", n, got)
	}
}

// -n asks media what it would do, and makes nothing: not even the show.
func TestAddDry(t *testing.T) {
	log := fakeTools(t)
	show := filepath.Join(t.TempDir(), "new")
	if out, err := runAdd(t, "-n", "-q", "-d", show, "https://example.com/v"); err != nil || out != "" {
		t.Fatalf("printed %q, %v", out, err)
	}
	if exists(show) || !strings.Contains(calls(t, log), "media fetch|-n|-q|") {
		t.Errorf("-n made the show, or did not ask media: %s", calls(t, log))
	}
}

// Episodes in a shelf of shows would make it one show and hide the rest.
func TestAddShelf(t *testing.T) {
	fakeTools(t)
	root := t.TempDir()
	mustWrite(t, filepath.Join(root, "gta3", "One.mp3"), fakeMP3())
	_, err := runAdd(t, "-d", root, "https://example.com/v")
	if !errors.As(err, new(usageError)) || exists(filepath.Join(root, "Clip.mp3")) {
		t.Errorf("a shelf: %v", err)
	}
}

func TestPlaylistID(t *testing.T) {
	for raw, want := range map[string]string{
		"https://www.youtube.com/playlist?list=PLx_1-a":        "PLx_1-a",
		"https://www.youtube.com/watch?v=abc&list=PLy&index=2": "PLy",
	} {
		if got := playlistID(raw); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
	a, b := playlistID("https://example.com/@one/videos"), playlistID("https://example.com/@two/videos")
	if len(a) != 8 || a == b {
		t.Errorf("hashes %q and %q", a, b)
	}
}

func TestShellLine(t *testing.T) {
	got := shellLine([]string{"hear", "-l", "en", `C:\a b\it's.mp3`, "plain.mp3"})
	if want := `hear -l en 'C:\a b\it'\''s.mp3' plain.mp3`; got != want {
		t.Errorf("%s, want %s", got, want)
	}
}
