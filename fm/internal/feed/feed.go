// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

// Package feed renders a show as a podcast feed: RSS 2.0 with the iTunes and
// Podcasting 2.0 tags, and a Podcast Index chapters document per episode.
//
// The output is a pure function of the show's files and the addresses it is
// rendered for. An unchanged directory renders to the same bytes every time,
// which is what lets a server answer a client's conditional request with
// "not modified", and what keeps a client from seeing anything new.
package feed

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/assanoff/cmd/fm/internal/library"
)

// Links says where a feed's URLs point.
type Links struct {
	// Base is the scheme and host a client fetches from: the address the
	// feed itself was requested at, so it works over the network, a tunnel
	// or a domain without configuration.
	Base string
	// GUIDBase is the canonical address the episode GUIDs are built on.
	// Unlike Base it must never vary with how the feed is reached: a
	// changed GUID is a new episode to every client.
	GUIDBase string
	// Prefix is the path the shows hang under, "/radio" by default.
	Prefix string
}

// ShowURL is where the show's files are served from.
func (l Links) ShowURL(s *library.Show) string {
	return l.Base + l.Prefix + "/" + PathEscape(s.Name)
}

// FeedURL is the address to subscribe to.
func (l Links) FeedURL(s *library.Show) string {
	return l.ShowURL(s) + "/feed.xml"
}

// PageURL is the show's page in the browser.
func (l Links) PageURL(s *library.Show) string {
	return l.Base + "/s/" + PathEscape(s.Name)
}

// EpisodePageURL is the episode's page in the browser.
func (l Links) EpisodePageURL(s *library.Show, e *library.Episode) string {
	return l.PageURL(s) + "/" + PathEscape(e.Base)
}

// FileURL is the address of one of the show's files, with its modification
// time appended when given, so a replaced cover reaches clients that would
// otherwise keep the old one cached forever.
func (l Links) FileURL(s *library.Show, name string, mod time.Time) string {
	u := l.ShowURL(s) + "/" + PathEscape(name)
	if !mod.IsZero() {
		u += "?v=" + strconv.FormatInt(mod.Unix(), 10)
	}
	return u
}

// ChaptersURL is the episode's chapters document.
func (l Links) ChaptersURL(s *library.Show, e *library.Episode) string {
	return l.FileURL(s, e.Base+".chapters.json", time.Time{})
}

// guid names an episode for good. The form is the one radio wrote, so the
// clients that subscribed to it see the same episodes.
func (l Links) guid(s *library.Show, e *library.Episode) string {
	return l.GUIDBase + l.Prefix + "/" + PathEscape(s.Name) + "/" +
		PathEscape(e.Base)
}

// image is the art for an episode: its own, or the show's.
func (l Links) image(s *library.Show, e *library.Episode) string {
	switch {
	case e.Image != "":
		return l.FileURL(s, e.Image, e.ImageMod)
	case s.Cover != "":
		return l.FileURL(s, s.Cover, s.CoverMod)
	}
	return ""
}

// RSS renders the show's feed.
func RSS(s *library.Show, l Links) ([]byte, error) {
	set := s.Settings
	doc := rssDoc{
		Version:   "2.0",
		NsAtom:    "http://www.w3.org/2005/Atom",
		NsContent: "http://purl.org/rss/1.0/modules/content/",
		NsItunes:  "http://www.itunes.com/dtds/podcast-1.0.dtd",
		NsPodcast: "https://podcastindex.org/namespace/1.0",
		NsPsc:     "http://podlove.org/simple-chapters",
		Channel: channelXML{
			Title:     set.Title,
			Copyright: set.Copyright,
			Link:      cmpOr(set.Link, l.PageURL(s)),
			AtomLinkSelf: atomLink{
				Type: "application/rss+xml", Rel: "self", Href: l.FeedURL(s),
			},
			Language:       set.Language,
			Description:    set.Description,
			ItunesSummary:  set.Description,
			ItunesExplicit: set.Explicit,
			ItunesAuthor:   set.Author,
			ItunesOwner:    itunesOwner{Name: set.Author, Email: set.Email},
			ItunesKeywords: strings.ToLower(strings.ReplaceAll(set.Title, " ", ",")),
			ItunesCategory: itunesCategory{Text: set.Category},
		},
	}
	if s.Cover != "" {
		doc.Channel.ItunesImage = &itunesImage{
			Href: l.FileURL(s, s.Cover, s.CoverMod),
		}
	}
	for _, e := range s.Episodes {
		doc.Channel.Items = append(doc.Channel.Items, item(s, e, l))
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

func item(s *library.Show, e *library.Episode, l Links) itemXML {
	audioURL := l.FileURL(s, e.Audio, time.Time{})
	it := itemXML{
		Title: e.Title,
		GUID:  guidXML{Value: l.guid(s, e), IsPermaLink: "false"},
		Link:  l.EpisodePageURL(s, e),
		// The file's own date, not the moment of rendering: "now" would make
		// every episode new on every request.
		PubDate: e.Published.UTC().Format(time.RFC1123Z),
		Enclosure: enclosure{
			Type: "audio/mpeg", Length: strconv.FormatInt(e.Size, 10),
			URL: audioURL,
		},
		Description:       e.Description,
		ItunesSummary:     &cdataText{Text: summary(s, e, l)},
		ItunesEpisodeType: "full",
		ItunesDuration:    Clock(e.Duration),
		ItunesExplicit:    "false",
		PodcastChapters: &podcastChapters{
			Type: "application/json+chapters", URL: l.ChaptersURL(s, e),
		},
		ContentEncoded: cdataText{Text: content(s, e, l)},
	}
	if img := l.image(s, e); img != "" {
		it.ItunesImage = &itunesImage{Href: img}
	}
	if len(e.Chapters) > 0 {
		psc := &pscChapters{
			Xmlns: "http://podlove.org/simple-chapters", Version: "1.1",
		}
		for _, c := range e.Chapters {
			psc.Chapters = append(psc.Chapters, pscChapter{
				Start: int64(c.Start / time.Second), Title: c.Title, Href: c.URL,
			})
		}
		it.PscChapters = psc
	}
	for _, t := range e.Transcripts {
		it.PodcastTranscripts = append(it.PodcastTranscripts, podcastTranscript{
			Type: t.Type, URL: l.FileURL(s, t.File, time.Time{}),
		})
	}
	return it
}

// summary and content are the same thing in the two HTML shapes clients
// read: <itunes:summary> and <content:encoded>. Clients disagree about which
// one to render, so both carry the chapters and the links.
func summary(s *library.Show, e *library.Episode, l Links) string {
	var b strings.Builder
	if img := l.image(s, e); img != "" {
		fmt.Fprintf(&b, `<p><img src="%s" alt="" /></p>`, html.EscapeString(img))
	}
	writeChapters(&b, e)
	writeLinks(&b, s, e, l)
	return b.String()
}

func content(s *library.Show, e *library.Episode, l Links) string {
	var b strings.Builder
	for p := range strings.SplitSeq(e.Description, "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			b.WriteString("<p>" + strings.ReplaceAll(html.EscapeString(p),
				"\n", "<br />") + "</p>")
		}
	}
	if len(e.Chapters) > 0 {
		b.WriteString("<p>Chapters:</p>")
	}
	writeChapters(&b, e)
	if img := l.image(s, e); img != "" {
		fmt.Fprintf(&b, `<p><img src="%s" alt="" /></p>`, html.EscapeString(img))
	}
	writeLinks(&b, s, e, l)
	return b.String()
}

func writeChapters(b *strings.Builder, e *library.Episode) {
	if len(e.Chapters) == 0 {
		return
	}
	b.WriteString("<ul>")
	for _, c := range e.Chapters {
		title := html.EscapeString(c.Title)
		if c.URL != "" {
			title = `<a href="` + html.EscapeString(c.URL) + `">` + title + "</a>"
		}
		fmt.Fprintf(b, "<li><em>%s</em> &ndash; %s</li>", Stamp(c.Start), title)
	}
	b.WriteString("</ul>")
}

func writeLinks(b *strings.Builder, s *library.Show, e *library.Episode,
	l Links,
) {
	fmt.Fprintf(b, `<p><a href="%s">listen, with chapters and transcript</a></p>`,
		html.EscapeString(l.EpisodePageURL(s, e)))
	for _, t := range e.Transcripts {
		fmt.Fprintf(b, `<p><a href="%s">transcript (%s)</a></p>`,
			html.EscapeString(l.FileURL(s, t.File, time.Time{})),
			strings.TrimPrefix(fileExt(t.File), "."))
	}
}

// Chapters renders the Podcast Index chapters document the feed points at.
// https://github.com/Podcastindex-org/podcast-namespace/blob/main/chapters/jsonChapters.md
func Chapters(s *library.Show, e *library.Episode, l Links) ([]byte, error) {
	img := l.image(s, e)
	// An episode without a tracklist still gets a document, with an empty
	// list rather than null: a client may take "chapters": null as broken.
	doc := chaptersDoc{
		Version: "1.2.0", Title: e.Title, Img: img, Chapters: []chapterItem{},
	}
	for _, c := range e.Chapters {
		doc.Chapters = append(doc.Chapters, chapterItem{
			StartTime: c.Start.Seconds(), Title: c.Title, URL: c.URL, Img: img,
		})
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Clock writes a duration as M:SS or H:MM:SS, the form of itunes:duration
// and of the times on a page.
func Clock(d time.Duration) string {
	s := int64(d / time.Second)
	if h := s / 3600; h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, s%3600/60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// Count writes "1 chapter" and "15 chapters", for a page and for what a
// command says.
func Count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

// Stamp writes a time as HH:MM:SS, two-digit hours being what Apple
// Podcasts expects in a chapter list.
func Stamp(d time.Duration) string {
	s := int64(d / time.Second)
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s%3600/60, s%60)
}

// PathEscape escapes a path segment, '&' included, so the result reads the
// same in an HTTP request and in an XML attribute.
func PathEscape(s string) string {
	return strings.ReplaceAll(url.PathEscape(s), "&", "%26")
}

func fileExt(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i:]
	}
	return ""
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
