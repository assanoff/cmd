// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package library

import (
	"bufio"
	"maps"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// Defaults for what the files of a show do not say.
const (
	DefaultPort     = "3224"
	DefaultPrefix   = "/radio"
	defaultCategory = "Music"
	defaultLanguage = "en-us"
	defaultExplicit = "no"
)

// ShowConfig is the settings file of one show. It lives beside the episodes
// because the title, author and category describe the show, not the machine:
// copy the directory elsewhere and the feed still says the right thing.
const ShowConfig = "fm.conf"

// Config is the machine-wide part of the settings: ~/.config/fm/config, then
// the environment. A file may write a key with or without the FM_ prefix;
// the environment needs it, where a bare TITLE would collide with anything.
type Config struct {
	vals map[string]string // from the file
	over map[string]string // from flags, which outrank everything
}

// LoadConfig reads ~/.config/fm/config ($XDG_CONFIG_HOME/fm/config).
func LoadConfig() Config {
	c := Config{vals: map[string]string{}}
	if dir := configDir(); dir != "" {
		c.vals = loadKV(filepath.Join(dir, "fm", "config"))
	}
	return c
}

// With returns the config with key set to value, outranking the file and
// the environment: what a command-line flag says. An empty value changes
// nothing.
func (c Config) With(key, value string) Config {
	if value == "" {
		return c
	}
	over := maps.Clone(c.over)
	if over == nil {
		over = map[string]string{}
	}
	over[normKey(key)] = value
	return Config{vals: c.vals, over: over}
}

// Get returns a machine-wide setting: a flag, the environment, the file.
func (c Config) Get(key string) string {
	key = normKey(key)
	if v := c.over[key]; v != "" {
		return v
	}
	if v := os.Getenv(key); v != "" {
		return v
	}
	return c.vals[key]
}

// Port is where serve listens and what the canonical address points at.
func (c Config) Port() string {
	return firstNonEmpty(c.Get("PORT"), DefaultPort)
}

// Prefix is the URL path the shows hang under. It is part of the published
// contract: change it and every enclosure a subscriber already has stops
// resolving.
func (c Config) Prefix() string {
	return NormalizePrefix(firstNonEmpty(c.Get("PREFIX"), DefaultPrefix))
}

// BaseURL is the canonical address of this machine: BASE_URL if set, or the
// address a phone on the local network reaches it at.
//
// It names episodes, not only where they are. A GUID is built on it, and a
// GUID that changes makes a client treat every episode as new — so a library
// whose machine changes address should pin BASE_URL in the config once.
func (c Config) BaseURL() string {
	if v := c.Get("BASE_URL"); v != "" {
		return strings.TrimRight(v, "/")
	}
	host := LANIP()
	if host == "" {
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, c.Port())
}

// Settings is the channel metadata of one show.
type Settings struct {
	Title       string
	Author      string
	Email       string
	Description string
	Category    string
	Language    string
	Link        string
	Explicit    string
	Copyright   string
	Order       string // "newest" (the default), "oldest" or "name"

	// Speech is the language spoken, for a recogniser: the first part of
	// LANGUAGE ("en" of "en-us") when it is set, and empty when it is only
	// the default — guessing is better than being told wrong.
	Speech string
}

// settings resolves a show's settings, from general to specific: the
// defaults, ~/.config/fm/config, fm.conf in the show, the environment.
func (c Config) settings(dir, name string) Settings {
	local := loadKV(filepath.Join(dir, ShowConfig))
	get := func(key string) string {
		key = normKey(key)
		if v := os.Getenv(key); v != "" {
			return v
		}
		if v := local[key]; v != "" {
			return v
		}
		return c.vals[key]
	}
	title := firstNonEmpty(get("TITLE"), name)
	speech, _, _ := strings.Cut(strings.ToLower(get("LANGUAGE")), "-")
	return Settings{
		Title:       title,
		Author:      firstNonEmpty(get("AUTHOR"), title),
		Email:       firstNonEmpty(get("EMAIL"), name+"@podcast.local"),
		Description: firstNonEmpty(get("DESCRIPTION"), title),
		Category:    firstNonEmpty(get("CATEGORY"), defaultCategory),
		Language:    firstNonEmpty(get("LANGUAGE"), defaultLanguage),
		Link:        get("LINK"),
		Explicit:    firstNonEmpty(get("EXPLICIT"), defaultExplicit),
		Copyright:   get("COPYRIGHT"),
		Order:       strings.ToLower(get("ORDER")),
		Speech:      strings.TrimSpace(speech),
	}
}

// LANIP reports the address of the interface that carries default traffic.
// A UDP "connection" sends nothing; it only makes the kernel pick a route.
func LANIP() string {
	c, err := net.Dial("udp", "8.8.8.8:80")
	if err != nil {
		return ""
	}
	defer func() { _ = c.Close() }()
	addr, ok := c.LocalAddr().(*net.UDPAddr)
	if !ok || addr.IP == nil || addr.IP.IsLoopback() || addr.IP.To4() == nil {
		return ""
	}
	return addr.IP.String()
}

// NormalizePrefix makes "radio/", "/radio" and " /radio " one path, and "/"
// or nothing the root.
func NormalizePrefix(p string) string {
	p = strings.Trim(strings.TrimSpace(p), "/")
	if p == "" {
		return ""
	}
	return "/" + p
}

// loadKV reads a flat KEY=value file; a missing one holds nothing.
func loadKV(path string) map[string]string {
	vals := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return vals
	}
	defer func() { _ = f.Close() }()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		val = strings.Trim(strings.TrimSpace(val), `"'`)
		vals[normKey(key)] = val
	}
	return vals
}

func normKey(k string) string {
	k = strings.ToUpper(strings.TrimSpace(k))
	if !strings.HasPrefix(k, "FM_") {
		k = "FM_" + k
	}
	return k
}

// configDir is $XDG_CONFIG_HOME or ~/.config, where dev-env deploys configs;
// os.UserConfigDir would answer %AppData% here and ~/Library on macOS.
func configDir() string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config")
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
