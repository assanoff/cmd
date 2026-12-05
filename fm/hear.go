// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/assanoff/cmd/fm/internal/feed"
	"github.com/assanoff/cmd/fm/internal/library"
)

type hearOpts struct {
	model string
	ai    string // the program that transcribes; tests put a stand-in here
	sw    switches
}

// hearJob is one episode to transcribe.
type hearJob struct {
	name  string // show/episode, for messages
	audio string
	out   string // <episode>.srt
	dur   time.Duration
	lang  string // a hint for the recogniser, or empty to let it guess
}

func hearCommand() *command {
	fs := flag.NewFlagSet("hear", flag.ContinueOnError)
	o := hearOpts{ai: "ai"}
	fs.StringVar(&o.model, "m", "", "model or ai role to transcribe with (default: ai's asr role)")
	o.sw.register(fs, "transcribe again the episodes that have their .srt")
	return &command{
		name:  "hear",
		usage: "hear [-m model] [-f] [-n] [-q] [dir|audio...]",
		short: "Transcribe the episodes marked in fm.hear into .srt, through ai hear",
		flags: fs,
		run: func(ctx context.Context, args []string) error {
			jobs, err := hearJobs(args, &o.sw)
			if err != nil {
				return err
			}
			return hear(ctx, jobs, &o)
		},
	}
}

// hearJobs works out what to transcribe. A directory, a show or a shelf of
// them, gives the episodes its fm.hear lists marked; an audio file named on
// the command line is transcribed whatever the list says. An episode that
// has a timed transcript already is left out, unless -f.
func hearJobs(args []string, sw *switches) ([]hearJob, error) {
	if len(args) == 0 {
		args = []string{"."}
	}
	var (
		jobs          []hearJob
		seen          = map[string]bool{}
		marked, ready int
	)
	add := func(j hearJob) {
		if seen[j.audio] {
			return
		}
		seen[j.audio] = true
		marked++
		if !sw.force && (exists(j.out) || exists(stem(j.audio)+".vtt")) {
			ready++
			return
		}
		jobs = append(jobs, j)
	}
	for _, arg := range args {
		info, err := os.Stat(arg)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			j, err := fileJob(arg)
			if err != nil {
				return nil, err
			}
			add(j)
			continue
		}
		listed, err := markedJobs(arg, sw)
		if err != nil {
			return nil, err
		}
		for _, j := range listed {
			add(j)
		}
	}
	switch {
	case marked == 0:
		sw.say("nothing is marked: uncomment episodes in a show's %s "+
			"(fm init writes one)", library.HearList)
	case ready > 0:
		sw.say("skipping %d of %s, transcribed already", ready,
			feed.Count(marked, "marked episode"))
	}
	return jobs, nil
}

// markedJobs lists the episodes the fm.hear files under root mark.
func markedJobs(root string, sw *switches) ([]hearJob, error) {
	lib, err := library.Open(root, library.LoadConfig())
	if err != nil {
		return nil, err
	}
	shows, err := lib.Shows()
	if err != nil {
		return nil, err
	}
	var jobs []hearJob
	for _, s := range shows {
		m, err := s.Marked()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.Name, err)
		}
		for _, line := range m.Unmatched {
			sw.say("%s/%s: no such episode", s.Name, line)
		}
		for _, e := range m.Episodes {
			jobs = append(jobs, episodeJob(s, e))
		}
	}
	return jobs, nil
}

// fileJob is an audio file named on the command line. When it is an episode
// of a show, the show says its language.
func fileJob(path string) (hearJob, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return hearJob{}, err
	}
	dir := filepath.Dir(abs)
	if lib, err := library.Open(dir, library.LoadConfig()); err == nil {
		if s, err := lib.Show(filepath.Base(dir)); err == nil {
			if e, err := s.Episode(filepath.Base(stem(abs))); err == nil {
				return episodeJob(s, e), nil
			}
		}
	}
	return hearJob{name: filepath.Base(abs), audio: abs, out: stem(abs) + ".srt"}, nil
}

func episodeJob(s *library.Show, e *library.Episode) hearJob {
	audio := filepath.Join(s.Dir, e.Audio)
	return hearJob{
		name:  s.Name + "/" + e.Base,
		audio: audio,
		out:   stem(audio) + ".srt",
		dur:   e.Duration,
		lang:  s.Settings.Speech,
	}
}

// hear runs the jobs one after another. One episode failing is reported and
// the rest still run; an interrupt stops at once.
func hear(ctx context.Context, jobs []hearJob, o *hearOpts) error {
	if len(jobs) == 0 {
		return nil
	}
	var total time.Duration
	for _, j := range jobs {
		total += j.dur
	}
	if o.sw.dry {
		for _, j := range jobs {
			fmt.Println(j.out)
		}
		o.sw.say("would transcribe %s, %s of audio", feed.Count(len(jobs), "episode"),
			feed.Clock(total))
		return nil
	}
	ai, err := exec.LookPath(o.ai)
	if err != nil {
		return fmt.Errorf("ai is not installed: go install github.com/assanoff/cmd/ai@latest")
	}
	o.sw.say("transcribing %s, %s of audio", feed.Count(len(jobs), "episode"),
		feed.Clock(total))

	var failed bool
	for i, j := range jobs {
		o.sw.say("[%d/%d] %s, %s", i+1, len(jobs), j.name, feed.Clock(j.dur))
		start := time.Now()
		if err := transcribe(ctx, ai, j, o); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			o.sw.say("%s: %v", j.name, err)
			failed = true
			continue
		}
		o.sw.say("%s: done in %s", j.name, time.Since(start).Round(time.Second))
		fmt.Println(j.out)
	}
	if failed {
		return errors.New("some episodes were not transcribed")
	}
	return nil
}

// transcribe runs ai hear on one episode. The transcript goes to a hidden
// file first and takes its name only when it is complete: serve never shows
// half of one, and an interrupted run leaves nothing that looks finished.
func transcribe(ctx context.Context, ai string, j hearJob, o *hearOpts) error {
	tmp := filepath.Join(filepath.Dir(j.out), "."+filepath.Base(j.out)+".part")
	// --format rather than -f: ai 0.7 made -f mean --force, and the long
	// name is the one both sides of that change read the same way.
	args := []string{"hear", "--format", "srt", "-o", tmp}
	if o.model != "" {
		args = append(args, "-m", o.model)
	}
	if j.lang != "" {
		args = append(args, "-l", j.lang)
	}
	if o.sw.quiet {
		args = append(args, "-q")
	}
	args = append(args, "--", j.audio)

	cmd := exec.CommandContext(ctx, ai, args...)
	// Standard error carries whisper's progress and each line as it is
	// heard; standard output only the name of the file, which fm prints itself.
	cmd.Stderr = os.Stderr
	err := cmd.Run()
	if err == nil {
		err = os.Rename(tmp, j.out)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
