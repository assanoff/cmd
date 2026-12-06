// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/assanoff/cmd/fm/internal/feed"
	"github.com/assanoff/cmd/fm/internal/library"
	"github.com/assanoff/cmd/fm/internal/subs"
)

//go:embed tmpl
var tmplFS embed.FS

// pageTemplate is the layout with one page's content in it. Each page is its
// own set, since every one of them defines "content".
type pageTemplate = template.Template

var funcs = template.FuncMap{
	"clock": feed.Clock,
	"hours": hours,
	"date":  func(t time.Time) string { return t.Format("2 Jan 2006") },
	"secs":  secs,
	"inc":   func(i int) int { return i + 1 },
	"sub":   func(a, b time.Duration) time.Duration { return a - b },
	"count": feed.Count,
	"size":  size,
	"paras": paras,
}

func loadPages() (map[string]*pageTemplate, error) {
	pages := map[string]*pageTemplate{}
	for _, name := range []string{"index", "show", "episode", "search", "notfound"} {
		t, err := template.New("").Funcs(funcs).ParseFS(tmplFS,
			"tmpl/base.html", "tmpl/"+name+".html")
		if err != nil {
			return nil, err
		}
		pages[name] = t
	}
	return pages, nil
}

// version busts the browser's cache of the scripts and styles: a new build
// is a new URL.
var version = func() string {
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" &&
		bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return strconv.FormatInt(time.Now().Unix(), 36)
}()

// layout is what every page hands the layout.
type layout struct {
	Title   string
	Version string
	Crumbs  []crumb
	Feed    *crumb // the page's feed, for discovery by readers
	Search  bool   // whether the header has a search box
	Query   string // what the search box holds
	Content any
}

type crumb struct{ Name, URL string }

func (s *Server) page(w http.ResponseWriter, r *http.Request, name string,
	status int, l layout,
) {
	l.Version = version
	l.Search = s.opt.Search != nil
	var buf bytes.Buffer
	if err := s.pages[name].ExecuteTemplate(&buf, "base", l); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.page(w, r, "notfound", http.StatusNotFound, layout{Title: "Not found"})
}

// showCard is a show as the library page lists it.
type showCard struct {
	Title, Page, Art, Initials string
	Count                      int
	Duration                   time.Duration
}

func (s *Server) index(w http.ResponseWriter, r *http.Request) {
	shows, err := s.lib.Shows()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	l := s.pageLinks()
	var data struct {
		Shows    []showCard
		Episodes int
		Duration time.Duration
	}
	for _, sh := range shows {
		card := showCard{
			Title:    sh.Settings.Title,
			Page:     l.PageURL(sh),
			Initials: initials(sh.Settings.Title),
			Count:    len(sh.Episodes),
			Duration: sh.Duration(),
		}
		if sh.Cover != "" {
			card.Art = l.FileURL(sh, sh.Cover, sh.CoverMod)
		}
		data.Shows = append(data.Shows, card)
		data.Episodes += card.Count
		data.Duration += card.Duration
	}
	s.page(w, r, "index", http.StatusOK, layout{Title: "fm", Content: data})
}

// playable is what the player needs to know about an episode; a page
// writes it into data attributes.
type playable struct {
	ID, Src, Title, Show, Art, Page, ChaptersURL string
	Duration                                     time.Duration
}

func (s *Server) playable(sh *library.Show, e *library.Episode) playable {
	l := s.pageLinks()
	p := playable{
		ID:          sh.Name + "/" + e.Base,
		Src:         l.FileURL(sh, e.Audio, time.Time{}),
		Title:       e.Title,
		Show:        sh.Settings.Title,
		Page:        l.EpisodePageURL(sh, e),
		ChaptersURL: l.ChaptersURL(sh, e),
		Duration:    e.Duration,
	}
	switch {
	case e.Image != "":
		p.Art = l.FileURL(sh, e.Image, e.ImageMod)
	case sh.Cover != "":
		p.Art = l.FileURL(sh, sh.Cover, sh.CoverMod)
	}
	return p
}

type episodeRow struct {
	playable
	Published  time.Time
	Chapters   int
	Transcript bool
	Summary    string
}

func (s *Server) show(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.lookup(w, r)
	if !ok {
		return
	}
	l := s.pageLinks()
	share := feed.Links{Base: s.shareBase(r), Prefix: s.opt.Prefix}
	var data struct {
		Title, Description, Art, Initials, FeedURL string
		Count                                      int
		Duration                                   time.Duration
		Updated                                    time.Time
		Episodes                                   []episodeRow
	}
	data.Title = sh.Settings.Title
	if sh.Settings.Description != sh.Settings.Title {
		data.Description = sh.Settings.Description
	}
	data.Initials = initials(sh.Settings.Title)
	if sh.Cover != "" {
		data.Art = l.FileURL(sh, sh.Cover, sh.CoverMod)
	}
	data.FeedURL = share.FeedURL(sh)
	data.Count = len(sh.Episodes)
	data.Duration = sh.Duration()
	data.Updated = sh.Updated
	for _, e := range sh.Episodes {
		_, timed := e.Timed()
		data.Episodes = append(data.Episodes, episodeRow{
			playable:   s.playable(sh, e),
			Published:  e.Published,
			Chapters:   len(e.Chapters),
			Transcript: timed || len(e.Transcripts) > 0,
			Summary:    firstParagraph(e.Description),
		})
	}
	s.page(w, r, "show", http.StatusOK, layout{
		Title:   sh.Settings.Title,
		Crumbs:  []crumb{{sh.Settings.Title, l.PageURL(sh)}},
		Feed:    &crumb{sh.Settings.Title, l.FeedURL(sh)},
		Content: data,
	})
}

type episodePage struct {
	playable
	ShowPage, FeedURL, Description, Text string
	Published                            time.Time
	Size                                 int64
	Chapters                             []library.Chapter
	Transcripts                          []transcriptLink
	Cues                                 []subs.Cue
}

type transcriptLink struct{ Name, URL string }

func (s *Server) episode(w http.ResponseWriter, r *http.Request) {
	sh, ok := s.lookup(w, r)
	if !ok {
		return
	}
	e, err := sh.Episode(r.PathValue("episode"))
	if err != nil {
		s.notFound(w, r)
		return
	}
	l := s.pageLinks()
	data := episodePage{
		playable:    s.playable(sh, e),
		ShowPage:    l.PageURL(sh),
		FeedURL:     l.FeedURL(sh),
		Description: e.Description,
		Published:   e.Published,
		Size:        e.Size,
		Chapters:    e.Chapters,
	}
	for _, t := range e.Transcripts {
		data.Transcripts = append(data.Transcripts, transcriptLink{
			Name: strings.TrimPrefix(filepath.Ext(t.File), "."),
			URL:  l.FileURL(sh, t.File, time.Time{}),
		})
	}
	data.Cues, data.Text = transcript(sh, e)
	s.page(w, r, "episode", http.StatusOK, layout{
		Title: e.Title + " — " + sh.Settings.Title,
		Crumbs: []crumb{
			{sh.Settings.Title, l.PageURL(sh)},
			{e.Title, l.EpisodePageURL(sh, e)},
		},
		Feed:    &crumb{sh.Settings.Title, l.FeedURL(sh)},
		Content: data,
	})
}

// searchHit is a place a query was found, with what the player needs to
// play its episode from there.
type searchHit struct {
	playable
	At    time.Duration
	Quote string
}

// search lists the places a query was said. A place in an episode the
// library no longer holds is left out. A search that fails says so on the
// page, with a 200: htmx swaps nothing in on an error status, and the box
// would seem to do nothing.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	if s.opt.Search == nil {
		s.notFound(w, r)
		return
	}
	var data struct {
		Query, Err string
		Hits       []searchHit
	}
	data.Query = strings.TrimSpace(r.URL.Query().Get("q"))
	if data.Query != "" {
		hits, err := s.opt.Search.Find(r.Context(), data.Query)
		if err != nil {
			data.Err = err.Error()
			if s.opt.Log != nil {
				s.opt.Log("search %q: %v", data.Query, err)
			}
		}
		for _, h := range hits {
			sh, err := s.lib.Show(h.Show)
			if err != nil {
				continue
			}
			e, err := sh.Episode(h.Episode)
			if err != nil {
				continue
			}
			data.Hits = append(data.Hits, searchHit{
				playable: s.playable(sh, e),
				At:       h.At,
				Quote:    h.Quote,
			})
		}
	}
	title, here := "Search", "/search"
	if data.Query != "" {
		title = data.Query + " — search"
		here += "?q=" + url.QueryEscape(data.Query)
	}
	s.page(w, r, "search", http.StatusOK, layout{
		Title:   title,
		Crumbs:  []crumb{{"search", here}},
		Query:   data.Query,
		Content: data,
	})
}

// transcript reads what was said: timed cues when there is a timed
// transcript, plain text when there is only that.
func transcript(sh *library.Show, e *library.Episode) ([]subs.Cue, string) {
	if t, ok := e.Timed(); ok {
		if b, err := os.ReadFile(filepath.Join(sh.Dir, t.File)); err == nil {
			if cues := subs.Parse(string(b)); len(cues) > 0 {
				return cues, ""
			}
		}
	}
	for _, t := range e.Transcripts {
		if t.Type == "text/plain" {
			if b, err := os.ReadFile(filepath.Join(sh.Dir, t.File)); err == nil {
				return nil, string(b)
			}
		}
	}
	return nil, ""
}

func firstParagraph(s string) string {
	p, _, _ := strings.Cut(strings.TrimSpace(s), "\n\n")
	return p
}

// paras writes text as paragraphs, a blank line apart, with single line
// breaks kept.
func paras(s string) template.HTML {
	var b strings.Builder
	s = strings.ReplaceAll(s, "\r", "")
	for p := range strings.SplitSeq(s, "\n\n") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		b.WriteString("<p>")
		b.WriteString(strings.ReplaceAll(template.HTMLEscapeString(p), "\n", "<br>"))
		b.WriteString("</p>")
	}
	return template.HTML(b.String()) //nolint:gosec // escaped above
}

// secs writes a time as seconds for a data attribute.
func secs(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', -1, 64)
}

// hours writes a long duration the way a library sums up: "37 h", "52 min".
func hours(d time.Duration) string {
	if d >= time.Hour {
		return fmt.Sprintf("%.0f h", d.Hours())
	}
	return fmt.Sprintf("%.0f min", d.Minutes())
}

func size(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.0f MB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%d KB", n>>10)
}

// initials stand in for missing art: "Vice City Stories" is "VC".
func initials(title string) string {
	var out []rune
	for w := range strings.FieldsFuncSeq(title, notAlnum) {
		r, _ := utf8.DecodeRuneInString(w)
		out = append(out, unicode.ToUpper(r))
		if len(out) == 2 {
			break
		}
	}
	return string(out)
}

func notAlnum(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}
