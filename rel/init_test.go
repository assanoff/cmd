// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// TestConfigTemplate: the file init writes is read without an error and sets
// what rel does without it.
func TestConfigTemplate(t *testing.T) {
	for _, m := range []module{
		{path: "example.com/shop", display: "shop"},
		{display: "site"},
		{name: "radio", path: "example.com/cmd/radio", display: "radio"},
		{path: "go"},
	} {
		t.Run(m.display, func(t *testing.T) {
			m.dir = t.TempDir()
			want, err := loadConfig(m.dir, m)
			if err != nil {
				t.Fatal(err)
			}
			text := configTemplate(m)
			file := filepath.Join(m.dir, configFile)
			if err := os.WriteFile(file, []byte(text), configMode); err != nil {
				t.Fatal(err)
			}
			got, err := loadConfig(m.dir, m)
			if err != nil {
				t.Fatalf("the template is not read: %v\n%s", err, text)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("with the template %+v, without it %+v", got, want)
			}
			install := "go install " + m.path + "@{version}"
			if has := strings.Contains(text, install); has != (m.name != "" ||
				m.path == "example.com/shop") {
				t.Errorf("the install line %q: %t in\n%s", install, has, text)
			}
		})
	}
}

// TestInit: init writes the file once, and prints it with --dry-run.
func TestInit(t *testing.T) {
	f := newFixture(t, nil)
	file := filepath.Join(f.dir, configFile)
	// The fixture has a file of its own, and no go.mod.
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	text := configTemplate(module{display: "shop"})
	f.want(exitOK, text, nil, "init", "--dry-run")
	if _, err := os.Stat(file); err == nil {
		t.Fatal("--dry-run wrote the file")
	}
	f.want(exitOK, "", []string{">> wrote " + file}, "init")
	got, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != text {
		t.Errorf("the file:\n%s\nwant:\n%s", got, text)
	}
	// What the user wrote is never replaced, with --force either.
	if err := os.WriteFile(file, []byte("verify: []\n"), configMode); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init"}, {"init", "--force"}} {
		f.want(exitFailure, "", []string{configFile + " exists"}, args...)
	}
	if got, _ := os.ReadFile(file); string(got) != "verify: []\n" {
		t.Errorf("the file was replaced: %q", got)
	}
}

// TestInitOfSeveralModules: without --module the file is that of the root,
// with it that of the module.
func TestInitOfSeveralModules(t *testing.T) {
	f := newModules(t)
	root := filepath.Join(f.dir, configFile)
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	f.want(exitOK, "", []string{">> wrote " + root}, "init")
	own := filepath.Join(f.dir, "radio", configFile)
	f.want(exitOK, "", []string{">> wrote " + own}, "--module", "radio", "init")
	got, err := os.ReadFile(own)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `message: "radio {version}"`) {
		t.Errorf("no first line of the module in:\n%s", got)
	}
	f.want(exitUsage, "", []string{"no such module: tv"}, "--module", "tv", "init")
}
