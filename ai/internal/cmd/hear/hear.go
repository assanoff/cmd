// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package hear transcribes speech to text.
package hear

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/assanoff/cmd/ai/internal/asr"
	"github.com/assanoff/cmd/ai/internal/cli"
	"github.com/assanoff/cmd/ai/internal/config"
	"github.com/assanoff/cmd/ai/internal/walk"
)

// Name is how this subcommand labels its own progress.
const Name = "ai hear"

const (
	Short = "Transcribe speech to text"
	long  = `Transcribes speech to text with whisper.cpp.

With no file arguments hear reads standard input and writes the transcript to
standard output. Anything ffmpeg can read is accepted. The transcript is
SubRip unless --format or the extension of -o says otherwise: the times are
what lets the rest of the pipeline say where things were said, and plain text
can always be had from subtitles but never the other way round.

Whisper writes each half minute with the text before it as a prompt, and on
music it can fall into a loop: one line, or "[Music]", over and over to the
end, and what was said meanwhile is lost. Four segments in a row that say the
same are taken for a loop, and their stretch is decoded again, half a minute
at a time from a clean start; what still repeats is kept once. Whisper also
jumps audio now and then, most of all over the music bed of an ad: twenty
seconds or more with no words are decoded again the same way, and what that
finds is taken if it says four words or more.

    ai hear lecture.mkv | ai recap -s chapters
    ai hear -l en -r ~/podcasts                 each episode.srt beside it
    ai hear --files-from hear.list              the episodes a list names`
)

// formats are what --format takes, the first being the default.
var formats = []string{"srt", "text", "json", "vtt"}

// Long is the help text. It ends with this machine's CPUs and the thread count
// a run would take from them, so --threads is chosen against the real number
// rather than a guess; a struct tag has to be a literal and cannot say it.
//
// Every run of ai builds this text, whatever the subcommand, so a bad
// AI_ASR_THREADS is reported in it rather than on standard error: ai recap has
// no business warning about a whisper setting.
func Long() string {
	var bad string
	n := config.ASRThreads(func(format string, args ...any) {
		bad = fmt.Sprintf(format, args...)
	})
	from := "half the logical CPUs, the default"
	switch {
	case bad != "":
		from = bad + ", so the default"
	case config.Value("AI_ASR_THREADS") != "":
		from = "set by AI_ASR_THREADS"
	}
	return fmt.Sprintf(`%s

This machine has %d logical CPUs; whisper decodes with %d threads (%s).
--threads N changes it for one run, AI_ASR_THREADS in the config for all.`,
		long, runtime.NumCPU(), n, from)
}

// Command is the subcommand's flags.
//
// The --ext default is the media set the old whisper wrapper accepted. It only
// filters directory walks; a file named on the command line is transcribed
// whatever it is called. It is spelled out in the tag rather than taken from a
// constant because a struct tag has to be a literal.
type Command struct {
	ctx context.Context

	Model   string `short:"m" long:"model" value-name:"NAME" description:"a role (asr, asr-fast) or an explicit whisper model (large-v3-turbo, base.en)"`
	Lang    string `short:"l" long:"lang" value-name:"CODE" description:"the language spoken, such as ru or en; empty autodetects"`
	To      string `short:"t" long:"to" value-name:"en" description:"translate the speech while transcribing; whisper translates only into English"`
	Format  string `long:"format" choice:"srt" choice:"text" choice:"json" choice:"vtt" description:"output format; defaults to the extension of -o, else srt"` //nolint:staticcheck // go-flags takes one choice tag per allowed value; SA5008 reads the repeat as a mistake
	Prompt  string `short:"p" long:"prompt" value-name:"TEXT" description:"seed the decoder with prior context: terminology, names, acronyms"`
	Words   bool   `long:"words" description:"include word-level timestamps (json and vtt)"`
	Exts    string `long:"ext" default:"mp3,mp4,wav,m4a,flac,ogg,opus,mkv,avi,mov,wmv,flv,webm,m4v,mpg,mpeg,aac" description:"comma-separated extensions to accept when walking directories"`
	Suffix  string `long:"suffix" value-name:"S" description:"append this to each output base name"`
	Threads int    `long:"threads" value-name:"N" description:"CPU threads for whisper; defaults to $AI_ASR_THREADS, else half the logical CPUs"`

	cli.Batch

	Args struct {
		Files []string `positional-arg-name:"file" description:"files or directories; none reads standard input"`
	} `positional-args:"yes"`
}

// New returns the subcommand bound to the run's context.
func New(ctx context.Context) *Command { return &Command{ctx: ctx} }

// Execute is the go-flags entry point.
func (c *Command) Execute([]string) error {
	if err := c.Check(); err != nil {
		return err
	}
	if c.To != "" && !strings.EqualFold(c.To, "en") {
		return cli.Usagef("-t %s: whisper translates only into English; "+
			"transcribe, then ai tr -t %s", c.To, c.To)
	}
	c.Format = cli.Format(c.Format, c.Output, formats[0], formats...)

	p := cli.NewPrinter(Name, c.Quiet)

	jobs, err := cli.Jobs(walk.Request{
		Args:      c.Args.Files,
		FilesFrom: c.FilesFrom,
		Recurse:   c.Recursive,
		Exts:      c.Exts,
		Out:       c.Output,
		OutDir:    c.OutputDir,
		Suffix:    c.Suffix,
		OutExt:    cli.FormatExt(c.Format),
		Report:    p.Printf,
	})
	if err != nil {
		return err
	}
	if len(jobs) == 0 {
		p.Printf("nothing to transcribe")
		return nil
	}

	// Before the model is loaded, not inside the run loop: a resumed batch
	// with nothing left to do should not pay for the load to discover that.
	// And before the plan, so that -n shows what a run would really do.
	jobs, err = cli.Pending(jobs, c.Force, p)
	if err != nil {
		return err
	}

	model := config.Resolve(c.Model, config.RoleASR)
	if c.DryRun {
		c.describe(jobs, model, c.threads(p))
		return nil
	}
	if len(jobs) == 0 {
		return nil
	}

	eng, err := asr.New(c.ctx, model, c.threads(p), p.Logger(), p)
	if err != nil {
		return err
	}
	defer eng.Close()

	return cli.Each(c.ctx, p, jobs, func(j walk.Job) error {
		return c.one(eng, p, j)
	})
}

// one transcribes a single input.
func (c *Command) one(eng *asr.Engine, p *cli.Printer, j walk.Job) error {
	p.Printf("%s", cli.DescribeInput(j.In))

	// A named file goes in by path so ffmpeg can seek within it; only a pipe
	// has to be read as a stream. See asr.TranscribePath.
	tr, err := c.decode(eng, p, j.In)
	if err != nil {
		return err
	}

	return cli.WriteOutput(j.Out, func(w io.Writer) error {
		return render(w, tr, c.Format)
	})
}

// decode transcribes one input. Standard input can only be streamed, which
// means an unstreamable container piped in still fails; naming the file
// instead is the fix, and that is the usual way of asking anyway.
func (c *Command) decode(eng *asr.Engine, p *cli.Printer, in string) (asr.Transcription, error) {
	if in == "-" {
		return eng.Transcribe(c.ctx, os.Stdin, c.options(p))
	}
	return eng.TranscribePath(c.ctx, in, c.options(p))
}

func (c *Command) options(p *cli.Printer) asr.Options {
	o := asr.Options{
		Language:  cmp.Or(c.Lang, config.Value("AI_LANG")),
		Prompt:    c.Prompt,
		Translate: c.To != "",
		Words:     c.Words,
	}
	if !p.Quiet() {
		// Whisper says nothing until it is finished, so this is the only sign
		// of life a long recording gives. It reports the length of the audio
		// too, because "4m0s elapsed" means one thing against five minutes of
		// speech and quite another against two hours.
		o.Waiting = func(elapsed, audio time.Duration) {
			p.Printf("still decoding: %s so far, %s of audio", elapsed, audio.Round(time.Second))
		}

		// Decoding shows as it happens, on standard error so the transcript on
		// standard output stays clean.
		o.OnSegment = func(seg asr.Segment) {
			text := strings.TrimSpace(seg.Text)
			if text == "" {
				return
			}
			p.Raw(fmt.Sprintf("  %s  %s\n", stamp(seg.StartMs, "."), text))
		}

		o.Looped = func(text string, times int, from, to time.Duration) {
			p.Printf("whisper looped on %q, %d times: decoding %s–%s again",
				text, times, clock(from), clock(to))
		}

		o.Holed = func(from, to time.Duration, words int) {
			found := "nothing"
			if words > 0 {
				found = fmt.Sprintf("%d words", words)
			}
			p.Printf("no words in %s–%s: decoded again, %s",
				clock(from), clock(to), found)
		}
	}
	return o
}

// clock writes a time as H:MM:SS, as a player shows it.
func clock(d time.Duration) string {
	s := int64(d / time.Second)
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s%3600/60, s%60)
}

// threads is how many CPU threads whisper decodes with: the flag, then the
// config, then the default.
func (c *Command) threads(p *cli.Printer) int {
	if c.Threads > 0 {
		return c.Threads
	}
	return config.ASRThreads(p.Printf)
}

// describe prints what a run would do. This is the payload of -n, so it goes
// to standard output.
func (c *Command) describe(jobs []walk.Job, model string, threads int) {
	fmt.Printf("model   %s\n", model)
	fmt.Printf("format  %s\n", c.Format)
	fmt.Printf("threads %d\n", threads)
	cli.PrintPlan(jobs)
}
