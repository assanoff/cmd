// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package see implements the "see" subcommand: read what a picture, or a
// video frame by frame, shows with a local vision model.
package see

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/assanoff/cmd/ai/internal/cli"
	"github.com/assanoff/cmd/ai/internal/config"
	"github.com/assanoff/cmd/ai/internal/llm"
	"github.com/assanoff/cmd/ai/internal/walk"
)

// Name is how this subcommand labels its own progress.
const Name = "ai see"

// Short and Long are what go-flags prints for this subcommand.
const (
	Short = "Read the text or the contents of pictures and videos with a local vision model"
	Long  = `Reads pictures and videos of a screen with a local vision model and writes
what they show as Markdown: a slide with its title and its points, text as
text, source code in a code block.

With no file arguments see reads one picture from standard input and writes
to standard output. PNG, JPEG, WebP, BMP and GIF are read:

    ai see slide.png
    ai see -r ./frames                          each frame.md beside it
    ai see -p 'what does this chart show?' chart.png

A video is read through ffmpeg, screen by screen. One quick pass finds where
the picture changes, a lecturer's camera in a corner aside; then one frame of
every screen is read, the last, where a slide that builds up is complete. Each
screen is written under a heading with the time it appeared at, and a screen
the next one covers (a point was added, a line was typed) is left out:

    ai see lecture.mp4                          lecture.md beside it
    ai see -r ./course                          every video and picture there

The pass takes seconds for an hour of video, and reading 10 to 30 seconds a
screen, so two hours of slides that change once a minute take about half an
hour to an hour.
A screen that never stands still, such as code being typed or scrolled, is
read with two flags. --still is how many seconds a screen must stand to be
read at all, and --every is how often a screen that keeps changing is read:

    ai see --every 5 --still 1 lesson.mp4       more attentive, slower
    ai see --every 30 lecture.mp4               slides only, faster

The model is the one of the see role, and it must be one that takes pictures,
such as Qwen3.5 or Gemma 4:

    ai stack use see unsloth/Qwen3.5-4B-UD-Q4_K_XL

A model spends a set number of tokens on a picture, and its default is sized
for a photograph. Small text needs more: --image-tokens raises it, up to what
the model takes (1120 for Gemma 4, 4096 for Qwen). A small model misreads a
character now and then, so check what matters.`
)

// transcribe is the instruction when -p gives none. It names what a plain
// reading of a screen gets wrong: an editor's line numbers and status lines
// come out as text, code loses its indentation, and a ligature is copied as
// the arrow it is drawn as.
const transcribe = "This picture is a screen: a slide, a document or a code " +
	"editor. Write down what it says as Markdown, in the language it is " +
	"written in, without translating. If the screen has a title, begin " +
	"with it as a \"## \" heading; do not make one up. Keep lists as " +
	"lists. Put source code in a fenced code block with its language, " +
	"exactly as written, with its indentation and without the editor's " +
	"line numbers; a font may draw \"<-\", \"!=\", \":=\" and the like " +
	"as one glyph: write them as plain characters. For a diagram, list " +
	"the labels of its parts and say in a line what it shows; do not " +
	"draw it, and make no table of it. Leave out window titles, menus, " +
	"status lines and a person on camera. Output only the Markdown, with " +
	"no comment. If there is nothing to read, output nothing."

// Command is the subcommand's flags. go-flags fills it in from the command
// line and then calls Execute.
type Command struct {
	// ctx carries the interrupt signal from main. go-flags calls Execute with
	// no context of its own, so the only way in is a field.
	ctx context.Context

	Prompt      string  `short:"p" long:"prompt" value-name:"TEXT" description:"what to ask about the picture; without it the screen is written down as Markdown"`
	PromptFile  string  `short:"P" long:"prompt-file" value-name:"FILE" description:"read the question from this file"`
	Model       string  `short:"m" long:"model" value-name:"NAME" description:"the see role or a canonical provider/modelID of a vision model"`
	Every       float64 `long:"every" value-name:"SECONDS" default:"10" description:"in a video, read a screen that keeps changing once in this many seconds"`
	Still       float64 `long:"still" value-name:"SECONDS" default:"2" description:"in a video, read only a screen that stood still this long"`
	ImageTokens int     `long:"image-tokens" value-name:"N" description:"tokens the model may spend on one picture; defaults to $AI_SEE_TOKENS, else the model's own"`
	Temp        float64 `short:"T" long:"temperature" default:"0" description:"sampling temperature; negative leaves the model default"`
	MaxTokens   int     `long:"max-tokens" default:"4096" description:"cap the answer length in tokens"`
	Format      string  `long:"format" choice:"md" choice:"json" description:"output format; defaults to the extension of -o, else md"` //nolint:staticcheck // go-flags takes one choice tag per allowed value; SA5008 reads the repeat as a mistake
	Exts        string  `long:"ext" default:"png,jpg,jpeg,webp,bmp,gif,mp4,m4v,mkv,mov,webm,avi" description:"comma-separated extensions to accept when walking directories"`
	Suffix      string  `long:"suffix" value-name:"S" description:"append this to each output base name"`

	cli.Batch

	Args struct {
		Files []string `positional-arg-name:"file" description:"pictures, videos or directories; none reads a picture from standard input"`
	} `positional-args:"yes"`
}

// New returns the subcommand bound to the run's context.
func New(ctx context.Context) *Command { return &Command{ctx: ctx} }

// Execute is the go-flags entry point.
func (c *Command) Execute([]string) error {
	if err := c.Check(); err != nil {
		return err
	}
	if c.ImageTokens < 0 {
		return cli.Usagef("--image-tokens must not be negative")
	}
	if c.Every <= 0 {
		return cli.Usagef("--every must be more than zero")
	}
	if c.Still < 0 {
		return cli.Usagef("--still must not be negative")
	}
	c.Format = cli.Format(c.Format, c.Output, "md", "md", "json")

	p := cli.NewPrinter(Name, c.Quiet)

	prompt, err := c.instruction()
	if err != nil {
		return err
	}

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
		p.Printf("nothing to look at")
		return nil
	}

	// Before the model is loaded and before the plan, as in ask: a batch with
	// nothing left to do should not pay for the load, and -n shows what a run
	// would really do.
	jobs, err = cli.Pending(jobs, c.Force, p)
	if err != nil {
		return err
	}

	model := config.Resolve(c.Model, config.RoleSee)
	if model == "" {
		return cli.NotSetupf("no model reads pictures yet: bind one with " +
			"\"ai stack use see <model>\", or name it with -m")
	}
	tokens := c.ImageTokens
	if tokens == 0 {
		tokens = config.Int("AI_SEE_TOKENS", 0, p.Printf)
	}
	if c.DryRun {
		c.describe(jobs, model, prompt, tokens)
		return nil
	}
	if len(jobs) == 0 {
		return nil
	}

	eng, err := llm.NewSeer(c.ctx, model, tokens, p.Logger(), p)
	if err != nil {
		return err
	}
	defer eng.Close()

	return cli.Each(c.ctx, p, jobs, func(j walk.Job) error {
		return c.one(eng, p, j, prompt)
	})
}

// one reads a single input: a picture, or a video frame by frame.
func (c *Command) one(eng *llm.Engine, p *cli.Printer, j walk.Job, prompt string) error {
	if isVideo(j.In) {
		return c.video(eng, p, j, prompt)
	}

	data, typ, err := picture(j.In)
	if err != nil {
		return err
	}

	p.Printf("%s", cli.DescribeInput(j.In))

	return cli.WriteOutput(j.Out, func(w io.Writer) error {
		if c.Format == "json" {
			return eng.ChatJSON(c.ctx, w, c.request(prompt, data, typ))
		}
		text, err := c.read(eng, p, prompt, data, typ)
		if err != nil || text == "" {
			return err
		}
		_, err = io.WriteString(w, text+"\n")
		return err
	})
}

// read asks the model about one picture and returns the answer, without the
// blank lines around it.
//
// The answer is watched as it comes. A small model now and then falls into
// writing one line over and over (the empty rows of a table it saw in a
// diagram) and goes on to the limit of tokens: minutes of work for a page of
// nothing. When a line has come loopLines times in a row the model is
// stopped, and the answer ends with that line once.
func (c *Command) read(eng *llm.Engine, p *cli.Printer, prompt string, data []byte, typ string) (string, error) {
	ctx, stop := context.WithCancel(c.ctx)
	defer stop()

	g := &guard{stop: stop}
	_, err := eng.Stream(ctx, g, c.request(prompt, data, typ), io.Discard)
	if g.looped {
		p.Printf("the model began to repeat a line and was stopped")
		return g.text(), nil
	}
	if err != nil {
		return "", err
	}
	return g.text(), nil
}

// loopLines is how many times in a row a line may come before the model is
// taken to be going round in a circle. Code and lists repeat a line two or
// three times at most.
const loopLines = 8

// guard collects an answer and stops the model when it repeats itself.
type guard struct {
	stop   func()
	buf    strings.Builder
	last   string // the last whole line
	run    int    // how many times in a row it has come
	keep   int    // the length of the answer up to the first of them
	looped bool
}

func (g *guard) Write(b []byte) (int, error) {
	if g.looped {
		return len(b), nil
	}
	for _, ch := range b {
		g.buf.WriteByte(ch)
		if ch != '\n' {
			continue
		}
		all := g.buf.String()
		start := strings.LastIndexByte(all[:len(all)-1], '\n') + 1
		// The line as it is written: eight braces that close eight blocks
		// are indented eight ways, and are not one line repeated.
		if line := all[start:]; line == g.last {
			g.run++
		} else {
			g.last, g.run, g.keep = line, 1, len(all)
		}
		if g.run >= loopLines {
			g.looped = true
			g.stop()
			break
		}
	}
	return len(b), nil
}

// text is the answer: all of it, or up to the first of the repeated lines.
func (g *guard) text() string {
	s := g.buf.String()
	if g.looped {
		s = s[:g.keep]
	}
	return strings.Trim(s, "\r\n")
}

// request is the question about one picture.
func (c *Command) request(prompt string, data []byte, typ string) llm.Request {
	return llm.Request{
		User:        prompt,
		Temperature: c.Temp,
		MaxTokens:   c.MaxTokens,
		Thinking:    new(bool), // reading needs no reasoning, and it costs minutes
		Image:       data,
		ImageType:   typ,
	}
}

// picture reads the input and names its format the way a data URL does.
func picture(in string) ([]byte, string, error) {
	r, done, err := cli.OpenInput(in)
	if err != nil {
		return nil, "", err
	}
	defer done()

	data, err := io.ReadAll(r)
	if err != nil {
		return nil, "", err
	}
	kind := http.DetectContentType(data)
	typ, ok := strings.CutPrefix(kind, "image/")
	if !ok && strings.HasPrefix(kind, "video/") {
		return nil, "", cli.Usagef("%s is a video: name it as a file, with "+
			"its extension, for ffmpeg to read", cli.DescribeInput(in))
	}
	if !ok {
		return nil, "", cli.Usagef("%s is not a picture (%s)",
			cli.DescribeInput(in), kind)
	}
	return data, typ, nil
}

// instruction resolves the question from -p or -P, or the default one.
func (c *Command) instruction() (string, error) {
	switch {
	case c.Prompt != "" && c.PromptFile != "":
		return "", cli.Usagef("-p and -P are mutually exclusive")
	case c.Prompt != "":
		return c.Prompt, nil
	case c.PromptFile == "":
		return transcribe, nil
	}
	s, err := cli.ReadText(c.PromptFile)
	if err != nil {
		return "", err
	}
	if s = strings.TrimSpace(s); s == "" {
		return "", cli.Usagef("%s is empty", c.PromptFile)
	}
	return s, nil
}

// describe prints what a run would do. This is the payload of -n, so it goes
// to standard output.
func (c *Command) describe(jobs []walk.Job, model, prompt string, tokens int) {
	fmt.Printf("model  %s\n", model)
	fmt.Printf("format %s\n", c.Format)
	if tokens > 0 {
		fmt.Printf("image  %d tokens\n", tokens)
	} else {
		fmt.Println("image  the model's default tokens")
	}
	if head, _, ok := strings.Cut(prompt, "\n"); ok {
		prompt = head + " ..."
	}
	fmt.Printf("prompt %s\n", prompt)
	video := slices.ContainsFunc(jobs, func(j walk.Job) bool {
		return isVideo(j.In)
	})
	if video {
		fmt.Printf("video  a screen that stood %gs; a changing one every %gs\n",
			c.Still, c.Every)
	}
	cli.PrintPlan(jobs)
}
