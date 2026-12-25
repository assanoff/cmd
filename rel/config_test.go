// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseConfig(t *testing.T) {
	cfg, err := parseConfig([]byte("verify:\n  - make lint\nsuggest: [commits, api]\nmessage: \"shop {version}\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Verify, []string{"make lint"}) ||
		!slices.Equal(cfg.Suggest, []string{sourceCommits, sourceAPI}) ||
		cfg.title(version{1, 2, 3}) != "shop v1.2.3" {
		t.Errorf("got %+v", cfg)
	}
	for _, tt := range []struct{ name, text, want string }{
		{"unknown key", "message: a\nverfy: [a]\n", `line 2: unknown key "verfy"`},
		{"unknown source", "suggest: [tags]\n", `unknown source "tags"`},
		{"no source", "suggest: []\n", "suggest: name"},
		{"empty command", "verify: ['']\n", "a command is empty"},
		{"long message", "message: \"a\\nb\"\n", "one line"},
		{"wrong type", "verify: {a: b}\n", "line 1"},
		{"a list", "- a\n", "line 1"},
		{"not YAML", "verify: [\n", "yaml"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			_, err := parseConfig([]byte(tt.text))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("got error %v, want one with %q", err, tt.want)
			}
		})
	}
}

func TestLoadConfig(t *testing.T) {
	f := newFixture(t, map[string]string{
		configFile:                           "verify: [root]\nmessage: \"root {version}\"\n",
		filepath.Join("radio", configFile):   "verify: []\nsuggest: [api]\n",
		filepath.Join("broken", configFile):  "color: red\n",
		filepath.Join("comment", configFile): "# nothing set\n",
	})
	load := func(name string) (config, error) {
		return loadConfig(f.dir, module{name, filepath.Join(f.dir, name), "example.com/" + name, name})
	}

	cfg, err := load("comment")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Verify, []string{"root"}) || cfg.Message != "root {version}" ||
		!slices.Equal(cfg.Suggest, []string{sourceAPI, sourceCommits}) {
		t.Errorf("a module that sets nothing: got %+v", cfg)
	}
	cfg, err = load("radio")
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Verify) != 0 || !slices.Equal(cfg.Suggest, []string{sourceAPI}) ||
		cfg.Message != "root {version}" {
		t.Errorf("a module over the root: got %+v", cfg)
	}
	if _, err := load("broken"); err == nil || !strings.Contains(err.Error(), `"color"`) {
		t.Errorf("an unknown key: got error %v", err)
	}

	empty := t.TempDir()
	cfg, err = loadConfig(empty, module{"", empty, "example.com/shop", "shop"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(cfg.Verify, []string{"go vet ./...", "go test -race ./..."}) ||
		cfg.Message != "shop {version}" {
		t.Errorf("the defaults of a Go module: got %+v", cfg)
	}
	cfg, err = loadConfig(empty, module{"", empty, "", "shop"})
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Verify) != 0 || !slices.Equal(cfg.Suggest, []string{sourceCommits}) {
		t.Errorf("the defaults without a go.mod: got %+v", cfg)
	}
}
