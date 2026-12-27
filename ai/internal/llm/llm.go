// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package llm is the one place in this program that runs a language model.
//
// It owns inference only. Installing and inspecting the model stack is package
// stack's job, and that one talks to the SDK's tools packages directly.
//
// ask, recap and tr all run text models, and each used to carry its own copy of
// the setup dance — pick a llama.cpp bundle, download it, initialize, open the
// model store, download the model, load it with AutoTune. Three copies meant
// three places to edit when the SDK moved, and they had already drifted in
// their error messages. There is one copy now, and it is this file.
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/ardanlabs/kronk/sdk/kronk"
	kmodel "github.com/ardanlabs/kronk/sdk/kronk/model"
	"github.com/ardanlabs/kronk/sdk/tools/libs"
	"github.com/ardanlabs/kronk/sdk/tools/models"

	"github.com/assanoff/cmd/ai/internal/cli"
)

// Engine owns the loaded language model. One engine serves every job in a run,
// which is the reason batching lives in the commands rather than in a shell
// loop: a loop would pay the model load per file, and a map-reduce over one
// document already makes many calls against one loaded model.
type Engine struct {
	krn    *kronk.Kronk
	name   string
	report *cli.Printer
}

// New installs whatever is missing and loads a model to chat with, as ask,
// recap and tr do. The SDK picks a llama.cpp bundle for this machine,
// downloads it and the model into ~/.kronk if they are not there yet, and
// reports progress through log.
//
// The model gets a context window of chatWindow tokens and no flash
// attention, two of AutoTune's choices overruled after measuring them on the
// Arc graphics of a Core Ultra 5 125H, which share the system's memory.
//
// AutoTune gave the 4B models a window of 131072 tokens and Qwen3-4B-2507 a
// cache of 9.6 GiB for it, near all the memory free while a recap runs. The
// biggest call made here is recap's: a 6000-token chunk, its prompt and up to
// 4096 tokens back. 32768 holds that with room for slides or a fold that did
// not converge, and reserves 4.5 GiB. The window did not change the speed:
// six minutes of a talk show took 70–78 s with 8192, 16384 or 131072. An
// input longer than the window fails at once, with the SDK saying so.
//
// Flash attention is on unless told otherwise, and on this machine it costs
// time. Qwen3-4B-2507 wrote 16.0–16.5 tokens a second without it and
// 12.9–14.3 with it, reading the prompt as fast or faster; a recap of 24
// minutes took 122 s instead of 170. Qwen3.5-4B read the prompt faster
// without it, 213–215 tokens a second against 180–182, and wrote as fast.
// A quantized cache needs flash attention, and at 32768 tokens AutoTune keeps
// it f16.
//
// Speculative decoding was tried as well, with Qwen3-0.6B drafting for the
// 4B: 8.8 tokens a second, slower than none, since both share one GPU.
func New(ctx context.Context, name string, log kronk.Logger, report *cli.Printer) (*Engine, error) {
	return load(ctx, name, log, report,
		kmodel.WithContextWindow(chatWindow),
		kmodel.WithFlashAttention(kmodel.FlashAttentionDisabled),
	)
}

// NewSeer is New for a model loaded to read pictures. tokens is how many
// tokens the projector may spend on one picture, and zero leaves the model's
// own default.
//
// The default is sized for a photograph, not for a page of text. Kronk 1.33.4
// gives Gemma 4 280 tokens and Qwen-VL 2116, and each model takes at most 1120
// and 4096. A 1280x720 frame of a code editor costs Qwen3.5-4B about 900
// tokens, and it reads the code right.
func NewSeer(ctx context.Context, name string, tokens int, log kronk.Logger, report *cli.Printer) (*Engine, error) {
	opts := []kmodel.Option{
		kmodel.WithContextWindow(seeWindow),
		kmodel.WithFlashAttention(kmodel.FlashAttentionDisabled),
	}
	if tokens > 0 {
		opts = append(opts, kmodel.WithImageTokenBudget(tokens))
	}
	return load(ctx, name, log, report, opts...)
}

// seeWindow is the context window of a model loaded to read pictures: one
// picture at its largest, the prompt and a page of answer.
const seeWindow = 16384

// chatWindow is the context window of a model loaded to chat; see New.
const chatWindow = 32768

// NewEmbedder is New for a model loaded only to embed: its context window is
// embedWindow tokens rather than the one AutoTune picks.
//
// AutoTune sizes the window for a conversation. For Qwen3-Embedding-0.6B it
// picked 32768 tokens and reserved 3.5 GiB of video memory for them, which an
// embedding never uses: the SDK embeds a text in one batch and cuts it to the
// batch, 2048 tokens, whatever the window. The reserve is not free, though.
// On the Arc graphics of a Core Ultra 5 125H every text took four to five
// times as long with it: a search query 0.66 s against 0.14 s, a minute of
// speech 0.68 s against 0.18 s. The vectors came out the same to the byte.
// A window of 1024 or 4096, or several sequences at once, was no faster than
// 2048 and is either shorter than the batch or bigger for nothing. Flash
// attention stays as AutoTune has it: turned off, as New does, it made
// embedding no faster and moved the vectors a little (a cosine of 0.9987 to
// the old ones at worst), so an index would mix two slightly different sets.
func NewEmbedder(ctx context.Context, name string, log kronk.Logger, report *cli.Printer) (*Engine, error) {
	return load(ctx, name, log, report, kmodel.WithContextWindow(embedWindow))
}

// embedWindow is the context window of a model loaded to embed: the prefill
// batch, the most of a text the SDK reads to embed it.
const embedWindow = 2048

func load(ctx context.Context, name string, log kronk.Logger, report *cli.Printer, opts ...kmodel.Option) (*Engine, error) {
	lib, err := libs.New(libs.WithDetect(ctx, log))
	if err != nil {
		return nil, cli.NotSetupf("selecting llama.cpp libraries: %w", err)
	}
	if _, err := lib.Download(ctx, log); err != nil {
		return nil, cli.NotSetupf("installing llama.cpp libraries: %w", err)
	}
	if err := kronk.Init(kronk.WithLibPath(lib.LibsPath())); err != nil {
		return nil, cli.NotSetupf("initializing llama.cpp: %w", err)
	}

	mdls, err := models.New()
	if err != nil {
		return nil, cli.NotSetupf("opening the model store: %w", err)
	}

	mp, err := mdls.Download(ctx, log, name)
	if err != nil {
		return nil, cli.NotSetupf("model %q: %w", name, err)
	}
	if len(mp.ModelFiles) == 0 {
		return nil, cli.NotSetupf("model %q has no files on disk", name)
	}

	// AutoTune lets the SDK size the context window and KV cache from the
	// model metadata and this machine's memory, except where opts say
	// otherwise.
	krn, err := kronk.New(append([]kmodel.Option{
		kmodel.WithModelFiles(mp.ModelFiles),
		// A multimodal model is two artifacts, weights and a projector, and
		// Download returns both. The SDK ignores an empty ProjFile, so passing
		// it unconditionally costs nothing for the text models the roles
		// normally name and is what stops a vision or omni model bound to a
		// role from loading without half of itself.
		kmodel.WithProjFile(mp.ProjFile),
		kmodel.WithAutoTune(true),
	}, opts...)...)
	if err != nil {
		return nil, cli.NotSetupf("loading model %q: %w", name, err)
	}

	return &Engine{krn: krn, name: name, report: report}, nil
}

// Close unloads the model. Failing to unload is worth reporting but never
// worth failing the run over: the answer is already written, which is why this
// returns nothing and reports instead.
func (e *Engine) Close() {
	// Deliberately not the run's context: Close runs on the way out of an
	// interrupted run too, and a cancelled context cannot unload a model.
	if err := e.krn.Unload(context.Background()); err != nil {
		e.report.Printf("unloading %s: %v", e.name, err)
	}
}

// Tokens counts the text the way this model will count it.
//
// Sizes have to come from the model's own tokenizer rather than a
// bytes-per-token guess. That guess is what makes naive chunkers overflow on
// Cyrillic: UTF-8 spends two bytes per letter there, so a byte estimate can be
// off by a factor of two in either direction depending on the vocabulary.
func (e *Engine) Tokens(ctx context.Context, text string) (int, error) {
	resp, err := e.krn.Tokenize(ctx, kmodel.D{"input": text})
	if err != nil {
		return 0, fmt.Errorf("tokenize: %w", err)
	}
	return resp.Tokens, nil
}

// Request is one call to the model.
//
// System and User are separate on purpose. Gluing an instruction and its text
// into one user message reads as a single block to the model, and a small one
// will answer by echoing the instruction back before the result — which lands
// the prompt on standard output and corrupts the pipeline. Separate roles keep
// the instruction out of the answer.
type Request struct {
	System      string
	User        string
	Temperature float64 // negative leaves the model default
	MaxTokens   int
	Thinking    *bool // nil leaves the model default

	// Image is a picture for the model to look at, and ImageType its format
	// as a MIME subtype: "png", "jpeg". Only a model loaded with its projector
	// reads it; see NewSeer.
	Image     []byte
	ImageType string
}

// payload builds the chat request the SDK takes.
func (r Request) payload() kmodel.D {
	var msgs []kmodel.D
	if r.System != "" {
		msgs = append(msgs, kmodel.TextMessage(kmodel.RoleSystem, r.System))
	}
	if len(r.Image) > 0 {
		// The picture goes before the words in one user turn: the order the
		// vision models were trained on.
		msgs = append(msgs, kmodel.ImageMessage(r.User, r.Image, r.ImageType)...)
	} else {
		msgs = append(msgs, kmodel.TextMessage(kmodel.RoleUser, r.User))
	}

	d := kmodel.D{
		"messages":   msgs,
		"max_tokens": r.MaxTokens,
	}
	if r.Temperature >= 0 {
		d["temperature"] = r.Temperature
	}
	if r.Thinking != nil {
		d["enable_thinking"] = *r.Thinking
	}
	return d
}

// Chat runs one request and returns the answer, trimmed.
func (e *Engine) Chat(ctx context.Context, req Request) (string, error) {
	resp, err := e.krn.Chat(ctx, req.payload())
	if err != nil {
		return "", err
	}
	if len(resp.Choices) == 0 || resp.Choices[0].Message == nil {
		return "", fmt.Errorf("the model returned no answer")
	}

	choice := resp.Choices[0]
	if choice.FinishReason() == kmodel.FinishReasonError {
		return "", fmt.Errorf("model error: %s", choice.Message.Content)
	}
	e.warnTruncated(choice)

	return strings.TrimSpace(choice.Message.Content), nil
}

// ChatJSON writes the whole response, token usage included. This is the first
// thing to look at when a prompt misbehaves.
func (e *Engine) ChatJSON(ctx context.Context, w io.Writer, req Request) error {
	resp, err := e.krn.Chat(ctx, req.payload())
	if err != nil {
		return err
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(resp)
}

// Stream writes the answer to w as it is generated, so a long reply shows
// progress instead of sitting silent.
//
// Reasoning does not go to w. It is worth watching but it is not the answer,
// and a pipeline that received it would be reading the model's notes as data;
// it goes to think instead, which may be nil to discard it.
//
// The bool reports whether anything was written, which is what lets the caller
// decide about a trailing newline.
func (e *Engine) Stream(ctx context.Context, w io.Writer, req Request, think io.Writer) (bool, error) {
	ch, err := e.krn.ChatStreaming(ctx, req.payload())
	if err != nil {
		return false, err
	}

	var wrote, reasoning bool
	for resp := range ch {
		if len(resp.Choices) == 0 {
			continue // a usage-only chunk
		}
		choice := resp.Choices[0]

		if choice.FinishReason() == kmodel.FinishReasonError {
			return wrote, fmt.Errorf("model error: %s", delta(choice).Content)
		}

		d := delta(choice)
		if d.Reasoning != "" {
			if think != nil {
				if _, err := io.WriteString(think, d.Reasoning); err != nil {
					return wrote, err
				}
				reasoning = true
			}
			continue
		}
		// The first content ends the reasoning block. Closing it here rather
		// than when the stream ends is what keeps the answer from running on
		// from the model's notes when both land on the same terminal.
		if reasoning && think != nil {
			reasoning = false
			if _, err := io.WriteString(think, "\n"); err != nil {
				return wrote, err
			}
		}
		if d.Content != "" {
			if _, err := io.WriteString(w, d.Content); err != nil {
				return wrote, err
			}
			wrote = true
		}

		e.warnTruncated(choice)
	}

	// An interrupted run ends the channel without an error of its own, so the
	// context is the only place the interruption is recorded.
	return wrote, ctx.Err()
}

// warnTruncated says so when an answer was cut off at its token cap. Silence
// here is the worst outcome: a summary that stops mid-sentence looks like a
// bad model rather than a budget that was too small.
func (e *Engine) warnTruncated(c kmodel.Choice) {
	if c.FinishReason() == kmodel.FinishReasonLength {
		e.report.Printf("a step hit --max-tokens and was cut short")
	}
}

// delta returns the incremental message of a streaming choice, or the complete
// one if the SDK filled that field instead.
func delta(c kmodel.Choice) kmodel.ResponseMessage {
	if c.Delta != nil {
		return *c.Delta
	}
	if c.Message != nil {
		return *c.Message
	}
	return kmodel.ResponseMessage{}
}
