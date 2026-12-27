// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package see

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/assanoff/cmd/ai/internal/cli"
	"github.com/assanoff/cmd/ai/internal/llm"
	"github.com/assanoff/cmd/ai/internal/walk"
)

// videoExts are the inputs read as a video. The extension decides and not
// the content: a video is hundreds of megabytes that only ffmpeg should open.
var videoExts = []string{
	".mp4", ".m4v", ".mkv", ".mov", ".webm", ".avi", ".ts", ".mpg", ".mpeg",
	".wmv", ".flv",
}

// isVideo reports whether the input is read as a video.
func isVideo(in string) bool {
	return slices.Contains(videoExts, strings.ToLower(filepath.Ext(in)))
}

// video reads a video: the screens it goes through are found first, in one
// pass of ffmpeg, and then a frame of each is read as a picture.
//
// Reading is the cost: 15 to 30 seconds a frame, against two seconds for
// ffmpeg to go through ten minutes of a lecture. So nothing is read twice: a
// slide that stands for five minutes is one frame, whatever its length.
func (c *Command) video(eng *llm.Engine, p *cli.Printer, j walk.Job, prompt string) error {
	name := cli.DescribeInput(j.In)
	p.Printf("%s: looking for the changes of the screen", name)

	sigs, err := watch(c.ctx, j.In)
	if err != nil {
		return err
	}
	shots := pick(screens(sigs, busy(sigs)), c.Every, c.Still)
	total := time.Duration(len(sigs)) * time.Second
	p.Printf("%s: %s, %d screens to read", name, stamp(total), len(shots))

	return cli.WriteOutput(j.Out, func(w io.Writer) error {
		out := &states{w: w, format: c.Format}

		for i, sh := range shots {
			if err := c.ctx.Err(); err != nil {
				return err
			}
			png, err := frame(c.ctx, j.In, sh.at())
			if err != nil {
				return err
			}
			if len(png) == 0 {
				continue // past the last frame
			}

			start := time.Now()
			text, err := c.read(eng, p, prompt, png, "png")
			if err != nil {
				return err
			}
			p.Printf("  [%s] %d/%d read in %s, %d lines", stamp(sh.from()),
				i+1, len(shots), time.Since(start).Round(time.Second),
				len(lines(text)))

			if err := out.add(sh.from(), text); err != nil {
				return err
			}
		}
		if err := out.close(); err != nil {
			return err
		}
		p.Printf("%s: %d screens written", name, out.n)
		return nil
	})
}

// The picture ffmpeg makes of every second: sigCols by sigRows cells, a cell
// the mean brightness of the pixels under it. That is enough to tell that the
// screen changed, and blind to the noise compression leaves in single pixels.
const (
	sigCols = 80
	sigRows = 45
	sigSize = sigCols * sigRows

	// sigNoise is how far the brightness of a cell moves with nothing
	// changed.
	sigNoise = 8
)

// watch goes through the video once and returns its picture at every second,
// each sigSize cells.
//
// One pass of ffmpeg, which scales the frames itself: ten minutes of a 720p
// lecture took 2 s on a Core Ultra 5 125H. Hardware decoding took 13 s, and
// decoding the key frames alone 0.5 s but with frames only where the encoder
// chose to put them.
func watch(ctx context.Context, path string) ([][]uint8, error) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, cli.NotSetupf("%s needs ffmpeg to read a video: %w",
			filepath.Base(path), err)
	}
	cmd := exec.CommandContext(ctx, bin,
		"-nostdin",
		"-loglevel", "error",
		"-i", path,
		"-an",
		"-vf", fmt.Sprintf("fps=1,scale=%d:%d:flags=area,format=gray",
			sigCols, sigRows),
		"-f", "rawvideo",
		"-",
	)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	var sigs [][]uint8
	var readErr error
	for {
		sig := make([]uint8, sigSize)
		if _, err := io.ReadFull(out, sig); err != nil {
			if !errors.Is(err, io.EOF) {
				readErr = err
			}
			break
		}
		sigs = append(sigs, sig)
	}

	// Wait after the read, never before: ffmpeg blocks writing to a pipe
	// nobody is draining.
	if err := cmd.Wait(); err != nil {
		return nil, failure(ctx, bin, path, stderr.String(), err)
	}
	if readErr != nil {
		return nil, fmt.Errorf("ffmpeg %s: %w", filepath.Base(path), readErr)
	}
	if len(sigs) == 0 {
		return nil, fmt.Errorf("%s: no picture to read", filepath.Base(path))
	}
	return sigs, nil
}

// differ reports whether a cell is not the same in two pictures.
func differ(a, b []uint8, i int) bool {
	d := int(a[i]) - int(b[i])
	return d > sigNoise || d < -sigNoise
}

// busy marks the cells that hold moving video, which says nothing about the
// screen: the lecturer's camera in a corner. Without it no two frames of a
// lecture are the same, and every second would be a new screen.
//
// Such a cell changes from one second to the next all the time, and that is
// what tells it from the screen: on a ten-minute lecture the cells of the
// camera changed in a quarter to more than a half of the seconds, and all but
// 64 of the other 3600 in less than 3%. In a coding lesson with a screen
// scrolling and being typed on, the cells of the code changed in less than a
// quarter too. The cells around a moving one are marked with it: the edge of
// the camera moves seldom, but when the lecturer leans over it stays changed.
//
// A video too short to count in, or one that moves all over, has no busy
// cells: there the whole frame is the screen.
func busy(sigs [][]uint8) []bool {
	mask := make([]bool, sigSize)
	pairs := len(sigs) - 1
	if pairs < busyMinPairs {
		return mask
	}

	moves := make([]int, sigSize)
	for t := 1; t < len(sigs); t++ {
		for i := range moves {
			if differ(sigs[t], sigs[t-1], i) {
				moves[i]++
			}
		}
	}

	marked := 0
	for i, n := range moves {
		if n*busyShare < pairs {
			continue
		}
		row, col := i/sigCols, i%sigCols
		for r := max(row-busyMargin, 0); r <= min(row+busyMargin, sigRows-1); r++ {
			for c := max(col-busyMargin, 0); c <= min(col+busyMargin, sigCols-1); c++ {
				if !mask[r*sigCols+c] {
					mask[r*sigCols+c] = true
					marked++
				}
			}
		}
	}
	if marked*busyShare > sigSize {
		return make([]bool, sigSize)
	}
	return mask
}

const (
	busyMinPairs = 20 // seconds of video needed to tell what moves
	busyShare    = 4  // a cell is busy when it moves in a quarter of the seconds
	busyMargin   = 3  // cells marked around a busy one
)

// screen is a stretch of the video where the picture stood still, from its
// first second to its last.
type screen struct {
	first, last int
}

// from is when the screen appeared.
func (s screen) from() time.Duration {
	return time.Duration(s.first) * time.Second
}

// at is the time of the frame to read: the end of the stretch, where a slide
// that builds up is complete, and half a second before its last picture,
// which ffmpeg may have taken half a second into the next screen.
func (s screen) at() time.Duration {
	at := time.Duration(s.last) * time.Second
	if s.last > s.first {
		at -= time.Second / 2
	}
	return at
}

// screens cuts the video where the picture changes: where one cell in 250,
// outside the busy ones, differs from the picture the stretch began with.
//
// Compared with the beginning of the stretch and not with the second before,
// so that a slow change adds up to a new screen. One cell in 250 is 15 cells:
// more than a mouse pointer leaves behind where it was and where it is, and
// less than a line of text.
func screens(sigs [][]uint8, mask []bool) []screen {
	var out []screen
	first := 0
	for t := 1; t < len(sigs); t++ {
		changed := 0
		for i := range mask {
			if !mask[i] && differ(sigs[t], sigs[first], i) {
				changed++
			}
		}
		if changed*screenShare >= sigSize {
			out = append(out, screen{first, t - 1})
			first = t
		}
	}
	return append(out, screen{first, len(sigs) - 1})
}

// screenShare: the picture changed when one cell in this many did.
const screenShare = 250

// pick chooses the screens worth reading. still is how many seconds a screen
// must stand to be read at all: less is a scroll or a transition on its way.
// every is how often a screen that keeps changing is read: one that follows
// the last reading sooner is skipped, unless it stood for half of every.
//
// On a five-minute coding lesson that is 20 frames, where a frame every ten
// seconds was 32, and every line of the finished file was still read; on a
// ten-minute lecture with slides 30, where it was 61.
//
// A video with nothing that stood still gets its longest screen read, so
// that a clip of a second is not answered with nothing.
func pick(all []screen, every, still float64) []screen {
	var out []screen
	last := -1 << 30
	for _, s := range all {
		stood := float64(s.last - s.first)
		if stood < still {
			continue
		}
		if float64(s.last-last) >= every || stood*2 >= every {
			out = append(out, s)
			last = s.last
		}
	}
	if len(out) == 0 && len(all) > 0 {
		longest := slices.MaxFunc(all, func(a, b screen) int {
			return (a.last - a.first) - (b.last - b.first)
		})
		out = append(out, longest)
	}
	return out
}

// frame is the picture of the video at a time, as a PNG. Nothing comes back,
// and no error, for a time past the last frame.
//
// One ffmpeg run a frame, seeking before the input: that lands on the frame
// of that very time and costs a fraction of a second against the quarter of a
// minute the model takes to read it.
func frame(ctx context.Context, path string, at time.Duration) ([]byte, error) {
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, cli.NotSetupf("%s needs ffmpeg to take frames: %w",
			filepath.Base(path), err)
	}
	cmd := exec.CommandContext(ctx, bin,
		"-nostdin",
		"-loglevel", "error",
		"-ss", strconv.FormatFloat(at.Seconds(), 'f', 3, 64),
		"-i", path,
		"-frames:v", "1",
		"-f", "image2pipe",
		"-c:v", "png",
		"-",
	)
	var stderr strings.Builder
	cmd.Stderr = &stderr

	out, err := cmd.Output()
	if err != nil {
		return nil, failure(ctx, bin, path, stderr.String(), err)
	}
	return out, nil
}

// failure is the error of an ffmpeg run: the interruption if there was one,
// else ffmpeg's own complaint, which is the last line it wrote.
func failure(ctx context.Context, bin, path, stderr string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	name := strings.TrimSuffix(filepath.Base(bin), filepath.Ext(bin))
	if msg := lines(stderr); len(msg) > 0 {
		return fmt.Errorf("%s %s: %s", name, filepath.Base(path), msg[len(msg)-1])
	}
	return fmt.Errorf("%s %s: %w", name, filepath.Base(path), err)
}

// state is what the screen said from a time on.
type state struct {
	at   time.Duration
	text string
}

// states writes what the screens of a video say, each state once.
//
// A reading is held back until the next one comes. If the next one covers it
// (says the same, or the same and more: a point was added to a slide, a line
// was typed), the two are one state: the later text, from the earlier time.
// Otherwise the one held back is written: the screen moved on.
type states struct {
	w      io.Writer
	format string
	held   *state
	n      int     // states written
	all    []state // the json format writes them together, at the end
}

// add takes the reading of the screen that appeared at a time.
func (s *states) add(at time.Duration, text string) error {
	text = strings.Trim(text, "\r\n")
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if s.held != nil && covers(text, s.held.text) {
		s.held.text = text
		return nil
	}
	if err := s.flush(); err != nil {
		return err
	}
	s.held = &state{at: at, text: text}
	return nil
}

// close writes the state still held back, and all of them in the json format.
func (s *states) close() error {
	if err := s.flush(); err != nil {
		return err
	}
	if s.format != "json" {
		return nil
	}
	type entry struct {
		At      string  `json:"at"`
		Seconds float64 `json:"seconds"`
		Text    string  `json:"text"`
	}
	out := make([]entry, 0, len(s.all))
	for _, st := range s.all {
		out = append(out, entry{stamp(st.at), st.at.Seconds(), st.text})
	}
	enc := json.NewEncoder(s.w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}

// flush writes the state held back, if there is one.
func (s *states) flush() error {
	st := s.held
	if st == nil {
		return nil
	}
	s.held = nil
	s.n++

	if s.format == "json" {
		s.all = append(s.all, *st)
		return nil
	}
	sep := ""
	if s.n > 1 {
		sep = "\n"
	}
	_, err := fmt.Fprintf(s.w, "%s%s\n", sep, timed(st.text, st.at))
	return err
}

// timed puts the time of a state into its Markdown the way a recap marks its
// chapters: at the end of the heading the text opens with, which becomes a
// second-level one, or in a heading of its own when the text has none.
func timed(text string, at time.Duration) string {
	head, rest, _ := strings.Cut(text, "\n")
	title := strings.TrimSpace(strings.TrimLeft(head, "#"))
	if !strings.HasPrefix(head, "#") || title == "" {
		return fmt.Sprintf("## [%s]\n\n%s", stamp(at), text)
	}
	return fmt.Sprintf("## %s [%s]\n%s", title, stamp(at), rest)
}

// covers reports whether a text says all that another does: every line of
// part is in whole, in the same order. Indentation and blank lines are not
// compared: a model does not keep them alike from one reading to the next.
func covers(whole, part string) bool {
	rest := lines(whole)
	for _, want := range lines(part) {
		i := slices.Index(rest, want)
		if i < 0 {
			return false
		}
		rest = rest[i+1:]
	}
	return true
}

// lines are the lines of a text that say something, without the space around
// them.
func lines(text string) []string {
	var out []string
	for line := range strings.SplitSeq(text, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

// stamp writes a time as HH:MM:SS, the way a recap marks its chapters.
func stamp(d time.Duration) string {
	s := int64(d / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s%3600/60, s%60)
}
