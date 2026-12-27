// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package config

import (
	"regexp"
	"slices"
	"strings"
)

// Role names a job a model does. The config says which model currently does
// it, so swapping a model is one edited line and every subcommand follows.
const (
	RoleFast    = "fast"
	RoleSmart   = "smart"
	RoleDeep    = "deep"
	RoleCode    = "code"
	RoleSee     = "see"
	RoleEmbed   = "embed"
	RoleASR     = "asr"
	RoleASRFast = "asr-fast"
)

// DefaultFast is the fallback when the config says nothing at all.
// Deliberately the smallest useful model, so a machine with no config still
// answers.
const DefaultFast = "unsloth/Qwen3-1.7B-UD-Q8_K_XL"

// DefaultEmbed is what ai embed loads when the config says nothing. It is
// multilingual, which a Russian transcript needs, and at 640 MB it fits beside
// a whisper model on a small GPU.
const DefaultEmbed = "Qwen/Qwen3-Embedding-0.6B-Q8_0"

// Backend says which native runtime a model needs. The two have separate
// library bundles and separate model stores, and mixing them up is the classic
// mistake here: KRONK_LIB_PATH does not select whisper.cpp, and a whisper model
// is a GGML .bin rather than a GGUF.
type Backend int

const (
	BackendLlama   Backend = iota // GGUF text models, llama.cpp
	BackendWhisper                // GGML speech models, whisper.cpp
)

func (b Backend) String() string {
	if b == BackendWhisper {
		return "whisper"
	}
	return "llama"
}

// Role binds a name the subcommands ask for to the config key that answers it
// and the default used when the config says nothing.
type Role struct {
	Name    string
	Key     string
	Backend Backend
	Default string
}

// Roles is the whole table, in the order status lists them.
var Roles = []Role{
	{RoleFast, "AI_MODEL_FAST", BackendLlama, DefaultFast},
	{RoleSmart, "AI_MODEL_SMART", BackendLlama, ""},
	{RoleDeep, "AI_MODEL_DEEP", BackendLlama, ""},
	{RoleCode, "AI_MODEL_CODE", BackendLlama, ""},
	{RoleSee, "AI_MODEL_SEE", BackendLlama, ""},
	{RoleEmbed, "AI_MODEL_EMBED", BackendLlama, DefaultEmbed},
	{RoleASR, "AI_ASR_MODEL", BackendWhisper, "large-v3-turbo"},
	{RoleASRFast, "AI_ASR_MODEL_FAST", BackendWhisper, "base"},
}

// fallbacks is what a role falls back to when nothing binds it.
//
// Having this in one table is the point of the package. The old per-command
// copies disagreed: "code" fell back to "fast" in ai-ask and to "smart" in
// ai-sum, so the same unbound role resolved to two different models depending
// on which command you asked. The chains below are the union, and every
// command now reads them.
//
// "asr-fast" deliberately does not fall back to "asr": asking for the fast
// transcriber and silently getting the large one is the opposite of the
// request.
//
// "see" falls back to nothing either: a model that reads pictures has a
// projector beside its weights, and the text models of the other roles have
// none, so they would answer about a picture they never saw.
//
// "deep" does fall back to "smart", and the asymmetry is deliberate. Asking
// for the slower, better model and getting the ordinary one costs you quality
// you hoped for; asking for the fast one and getting the slow one costs you an
// hour you did not budget. Only the second is a trap.
var fallbacks = map[string][]string{
	RoleFast:    {RoleFast},
	RoleSmart:   {RoleSmart, RoleFast},
	RoleDeep:    {RoleDeep, RoleSmart, RoleFast},
	RoleCode:    {RoleCode, RoleSmart, RoleFast},
	RoleSee:     {RoleSee},
	RoleEmbed:   {RoleEmbed},
	RoleASR:     {RoleASR},
	RoleASRFast: {RoleASRFast},
}

// Resolve turns a -m value into a model id. A known role walks its fallback
// chain; anything else is an explicit id and passes through untouched, so both
// spellings work:
//
//	ai ask -m smart -p 'review this design'
//	ai ask -m unsloth/Qwen3-1.7B-UD-Q8_K_XL -p hello
//
// An empty v takes the role in deflt, which is how each subcommand states its
// own preference: ask wants "fast", recap and tr want "smart", hear wants
// "asr".
func Resolve(v, deflt string) string {
	return ResolveFor(v, deflt, "")
}

// ResolveFor is Resolve for output written in lang: at every link of the chain
// the role's binding for that language, if the config has one, comes before
// the role's own. A role's own binding still beats a later link's binding for
// the language — "smart" asked for in English is AI_MODEL_SMART_EN, then
// AI_MODEL_SMART, and only then AI_MODEL_FAST_EN — because the language only
// refines which smart model, it does not make the fast one good enough.
func ResolveFor(v, deflt, lang string) string {
	name := strings.TrimSpace(v)
	if name == "" {
		name = deflt
	}

	chain, ok := fallbacks[name]
	if !ok {
		return name
	}

	// What the config binds beats any built-in default, even a default
	// belonging to an earlier link in the chain.
	for _, step := range chain {
		r, ok := LookupRole(step)
		if !ok {
			continue
		}
		if m := Value(r.ForLang(lang).Key); m != "" {
			return m
		}
		if m := Value(r.Key); m != "" {
			return m
		}
	}
	for _, step := range chain {
		if r, ok := LookupRole(step); ok && r.Default != "" {
			return r.Default
		}
	}
	return ""
}

// LookupRole finds a role by name, a language variant included: "smart:en" is
// the smart role bound again for English.
func LookupRole(name string) (Role, bool) {
	base, lang, variant := strings.Cut(name, ":")
	i := slices.IndexFunc(Roles, func(r Role) bool { return r.Name == base })
	if i < 0 {
		return Role{}, false
	}
	if !variant {
		return Roles[i], true
	}
	if langCode(lang) == "" {
		return Role{}, false
	}
	return Roles[i].ForLang(lang), true
}

// A role can be bound again for one output language: its key with the
// language code appended. AI_MODEL_SMART_EN names the smart model for
// summaries and translations written in English, and AI_MODEL_SMART stays the
// one for every other language.
//
// Models differ by language more than by size. Qwen3.5-4B summarises English
// faster and more accurately than Qwen3-4B-Instruct-2507, but asked for
// Russian it answers in English, and told twice it makes up Russian words;
// Qwen3-4B-2507 writes Russian well. One binding per role could only pick one
// of the two for both.

// langSuffix is what may follow a role's key in a variant's key. Two or three
// letters only: AI_ASR_MODEL_FAST is a role of its own, not AI_ASR_MODEL in a
// language called "fast".
var langSuffix = regexp.MustCompile(`^[A-Z]{2,3}$`)

// langCode turns a language as the flags spell it — "en", "EN", "en-US",
// "pt_BR" — into a variant's key suffix, or "" when it is not a code.
func langCode(lang string) string {
	code, _, _ := strings.Cut(strings.TrimSpace(lang), "-")
	code, _, _ = strings.Cut(code, "_")
	code = strings.ToUpper(code)
	if !langSuffix.MatchString(code) {
		return ""
	}
	return code
}

// ForLang is r bound again for lang: "smart:en", read from AI_MODEL_SMART_EN.
// A variant has no default of its own, since an unbound one falls back to r.
// A lang that is not a code gives r itself.
func (r Role) ForLang(lang string) Role {
	code := langCode(lang)
	if code == "" {
		return r
	}
	return Role{
		Name:    r.Name + ":" + strings.ToLower(code),
		Key:     r.Key + "_" + code,
		Backend: r.Backend,
	}
}

// Variants lists the language variants of r that the config or the
// environment binds, sorted by language.
func (r Role) Variants() []Role {
	var out []Role
	for _, key := range Keys() {
		code, ok := strings.CutPrefix(key, r.Key+"_")
		if !ok || !langSuffix.MatchString(code) {
			continue
		}
		if v := r.ForLang(code); v.Model() != "" {
			out = append(out, v)
		}
	}
	slices.SortFunc(out, func(a, b Role) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// RoleNames lists the roles for an error message.
func RoleNames() string {
	names := make([]string, len(Roles))
	for i, r := range Roles {
		names[i] = r.Name
	}
	return strings.Join(names, ", ")
}

// Model resolves a role to the model behind it, or "" when the role is unbound
// and has no default. An unbound role is not an error: nobody has to install a
// reranker to transcribe a lecture.
func (r Role) Model() string {
	if v := Value(r.Key); v != "" {
		return v
	}
	return r.Default
}

// BoundRoles returns the roles that actually resolve to a model, each followed
// by its bound language variants: those are models the stack has to install
// and gc has to keep, just as much as the roles'.
func BoundRoles() []Role {
	var out []Role
	for _, r := range Roles {
		if r.Model() != "" {
			out = append(out, r)
		}
		out = append(out, r.Variants()...)
	}
	return out
}

// KeptModels lists models gc must leave alone even though no role names them.
// Roles are not the only way a model gets used: the Kronk server hands models
// to anything that asks it, and those callers name a model directly rather
// than going through a role. Nothing in the config would otherwise mention
// such a model, so gc would read it as garbage.
//
// The value is a comma- or space-separated list of model ids.
func KeptModels() []string {
	return strings.FieldsFunc(Value("AI_MODELS_KEEP"), func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	})
}
