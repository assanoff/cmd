// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package main

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// configFile is the name of the configuration in the root of a repository or
// in the directory of a module.
const configFile = ".rel.yaml"

// The sources of a suggested version.
const (
	sourceAPI     = "api"
	sourceCommits = "commits"
)

// configKeys are the keys of the configuration, as in the tags of config.
const configKeys = "verify, suggest, message, released"

// config is the configuration of a release. A key left out of the file is nil
// or empty here, which an empty list is not.
type config struct {
	Verify  []string `yaml:"verify"`
	Suggest []string `yaml:"suggest"`
	Message string   `yaml:"message"`
	// Released are the lines printed after a release: where to watch what
	// the tag publishes, how to install the version.
	Released []string `yaml:"released"`
}

// loadConfig returns the configuration of m in the repository at root: that
// of the module over that of the root, over the defaults.
func loadConfig(root string, m module) (config, error) {
	cfg, err := readConfig(filepath.Join(root, configFile))
	if err != nil {
		return config{}, err
	}
	if m.name != "" {
		own, err := readConfig(filepath.Join(m.dir, configFile))
		if err != nil {
			return config{}, err
		}
		cfg = own.over(cfg)
	}
	defaults := config{
		Suggest: []string{sourceCommits},
		Message: m.display + " {version}",
	}
	if m.path != "" {
		defaults.Verify = []string{"go vet ./...", "go test -race ./..."}
		defaults.Suggest = []string{sourceAPI, sourceCommits}
	}
	return cfg.over(defaults), nil
}

// over returns c with the keys it does not set taken from base.
func (c config) over(base config) config {
	if c.Verify == nil {
		c.Verify = base.Verify
	}
	if c.Suggest == nil {
		c.Suggest = base.Suggest
	}
	c.Message = cmp.Or(c.Message, base.Message)
	if c.Released == nil {
		c.Released = base.Released
	}
	return c
}

// readConfig reads one configuration file. A missing file sets nothing.
func readConfig(file string) (config, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return config{}, nil
	}
	if err != nil {
		return config{}, fmt.Errorf("read the configuration: %w", err)
	}
	cfg, err := parseConfig(data)
	if err != nil {
		return config{}, fmt.Errorf("read the configuration %s: %w", file, err)
	}
	return cfg, nil
}

// parseConfig reads and checks the text of a configuration file.
func parseConfig(data []byte) (config, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return config{}, err
	}
	if len(doc.Content) == 0 {
		return config{}, nil // Empty, or nothing but comments.
	}
	// The keys are checked by hand: the package names the Go type in its
	// error for an unknown one.
	if top := doc.Content[0]; top != nil && top.Kind == yaml.MappingNode {
		for pair := range slices.Chunk(top.Content, 2) {
			key := pair[0]
			if !slices.Contains(strings.Split(configKeys, ", "), key.Value) {
				return config{}, fmt.Errorf("line %d: unknown key %q; the keys are %s",
					key.Line, key.Value, configKeys)
			}
		}
	}
	var cfg config
	if err := doc.Decode(&cfg); err != nil {
		return config{}, err
	}
	if err := cfg.validate(); err != nil {
		return config{}, err
	}
	return cfg, nil
}

// validate checks the values of the keys that are set.
func (c config) validate() error {
	for _, command := range c.Verify {
		if strings.TrimSpace(command) == "" {
			return errors.New("verify: a command is empty")
		}
	}
	if c.Suggest != nil && len(c.Suggest) == 0 {
		return fmt.Errorf("suggest: name %s, %s or both", sourceAPI, sourceCommits)
	}
	for _, source := range c.Suggest {
		if source != sourceAPI && source != sourceCommits {
			return fmt.Errorf("suggest: unknown source %q; the sources are %s and %s",
				source, sourceAPI, sourceCommits)
		}
	}
	if strings.Contains(strings.TrimSpace(c.Message), "\n") {
		return errors.New("message: it is the first line of the tag message; keep it to one line")
	}
	return nil
}

// title returns the first line of the tag message of v.
func (c config) title(v version) string {
	return expand(strings.TrimSpace(c.Message), v)
}

// expand puts the version v into text: {version} is v1.2.3 and {number} is
// 1.2.3, the form of an image tag.
func expand(text string, v version) string {
	text = strings.ReplaceAll(text, "{version}", v.String())
	return strings.ReplaceAll(text, "{number}",
		strings.TrimPrefix(v.String(), "v"))
}
