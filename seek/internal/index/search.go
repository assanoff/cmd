// Copyright 2026 Rustam Assanov. All rights reserved.
// Use of this source code is governed by an MIT-style
// license that can be found in the LICENSE file.

package index

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Hit is one place a query was found: the passage, and the moment in it.
type Hit struct {
	MediaID    int64
	Path       string
	Title      string
	Start, End time.Duration // the passage
	Text       string        // the passage
	Score      float64       // reciprocal rank fusion; only the order means anything

	At    time.Duration // where in the passage the answer is said
	Quote string        // what is said there

	// Similarity is the cosine similarity of the query and what is said at
	// At, from -1 to 1; 0 when there was no vector to compare.
	Similarity float64
}

// candidates is how many chunks each half of a search brings to the merge.
// Fusion can only reorder what the halves found, so this has to be well above
// the number of results asked for.
const candidates = 50

// rrfK is the constant of reciprocal rank fusion: each list scores a chunk
// 1/(rrfK+rank). 60 is the value of the paper that introduced it, and it keeps
// the top of one list from drowning a chunk both lists rank well.
const rrfK = 60

// Search finds the passages nearest to vec and the passages that share words
// with query, merges the two lists by rank, and returns the best limit of
// them, each pinned to its moment. The ranks are merged rather than the scores
// because a cosine distance and a bm25 score are on unrelated scales.
//
// Either half may be empty: a nil vec searches the words alone, and a query
// with no words in it searches the vector alone.
func (x *Index) Search(ctx context.Context, vec []float32, query string, limit int) ([]Hit, error) {
	n := max(candidates, 4*limit)
	score := map[int64]float64{}
	var agreed bool // some passage was found by both halves
	add := func(ids []int64) {
		for rank, id := range ids {
			_, seen := score[id]
			agreed = agreed || seen
			score[id] += 1 / float64(rrfK+rank+1)
		}
	}

	if len(vec) > 0 {
		ids, err := x.nearest(ctx, vec, n)
		if err != nil {
			return nil, err
		}
		add(ids)
	}
	if q := matchQuery(query); q != "" {
		ids, err := x.words(ctx, q, n)
		if err != nil {
			return nil, err
		}
		add(ids)
	}
	if len(score) == 0 {
		return nil, nil
	}

	hits, err := x.hits(ctx, score)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(hits, func(a, b Hit) int {
		return cmp.Or(
			cmp.Compare(b.Score, a.Score),
			cmp.Compare(a.Path, b.Path),
			cmp.Compare(a.Start, b.Start),
		)
	})
	hits = distinct(hits, len(hits))

	// When the halves agree on a passage, the fused score decides what is
	// shown, and only what is shown is pinpointed: a hit costs a query of
	// its own there, about 10 ms on a real archive, and pinpointing all the
	// candidates took 0.3–0.9 s a search, against 0.02 s for the rest of it.
	if agreed {
		hits = relevant(hits, limit, closeFused, fused)
		if err := x.pinpoint(ctx, vec, hits); err != nil {
			return nil, err
		}
		return hits, nil
	}
	// Otherwise how near the query a hit is decides, and that is known only
	// once every candidate is pinpointed.
	if err := x.pinpoint(ctx, vec, hits); err != nil {
		return nil, err
	}
	return relevant(hits, limit, closeEnough, similar), nil
}

// closeFused and closeEnough are how near the best hit another hit has to
// come to be shown at all, as a fraction of it: closeFused of its fused score
// when some passage was found both by meaning and by words, closeEnough of
// its similarity when none was.
//
// The nearest passages are always some distance away, so without a cut a
// search for a place mentioned once lists that place first and then, below
// it, every other file there is. The cut is relative because no absolute one
// works: a one-word query is far from everything, so "Домбай" scores 0.29
// against the only passage that mentions it, while a query about nothing in
// the index scores 0.28 against its nearest miss.
//
// The first cut was 0.85 of the best similarity, always, a guess made on
// three synthesized files. Measured on a real archive, twelve hours of radio
// from a game, ten files of talk shows and music stations with their ads,
// with 43 queries whose answers were known (names, paraphrases, Russian
// queries over English speech, and seven queries about nothing in it),
// similarity turned out to be a poor judge. It put an answer above a miss in
// 58% of pairs, hardly better than a coin, while the fused rank did in 78%.
// The pieces are why: ten seconds of a chorus, "we learned this night", is
// near every query in general and none in particular, so a song was often
// the best hit and the answer fell under 0.85 of it. With that cut the right
// place came first for 20 of the 36 queries that have one.
//
// A passage both halves found is the better evidence, so then the fused score
// decides, and 0.8 of it keeps, in practice, the passages found both ways at
// a rank near the best one's. Measured on the same queries against the old
// cut: the right place first for 27 of 36 instead of 20; 43% of the answers
// kept instead of 26%; 1.6 misses shown beside an answer instead of 3.1; 1.4
// places shown for a query about nothing instead of 5.3. 0.7 and 0.75 kept
// as many answers as 0.8 and showed more misses with them; 0.85 lost answers.
//
// Without such a passage — a query in another language than the speech, or
// with no word of it there — similarity decides, as before, with 0.9 rather
// than 0.85: on the Russian queries 0.9 showed half the misses and lost no
// answer, and the one miss over 0.85 on the synthesized files came to 0.87.
// Those queries find little either way: the right place came first for 4 of
// 7, where their English counterparts found it for 6.
//
// A reranker, bge-reranker-v2-m3 from Kronk's catalogue, was tried for the
// job and dropped. Scoring pieces, it pushed that 0.87 miss down to 0.001
// against its answer's 0.79, but it scores a short query near zero even
// against the right piece — "Домбай" 0.003, a query about nothing
// 0.000–0.001 — so it would need a relative cut of its own. Scoring passages,
// it put the wrong file first for "Домбай" and "кофе". And it is a second
// model, 600 MB to load, and 600 ms to score 15 pieces. If the misses that
// are left matter, qwen3-reranker-0.6b is the next thing to try, as an
// optional rerank role that is off unless bound.
const (
	closeFused  = 0.8
	closeEnough = 0.9
)

func fused(h Hit) float64   { return h.Score }
func similar(h Hit) float64 { return h.Similarity }

// relevant keeps the first limit hits whose by comes within cut of the best
// one. Hits that were never compared with a vector — a search by words alone,
// or an index made before pieces — all have a similarity of zero and are all
// kept.
func relevant(hits []Hit, limit int, cut float64, by func(Hit) float64) []Hit {
	var best float64
	for _, h := range hits {
		best = max(best, by(h))
	}
	var out []Hit
	for _, h := range hits {
		if len(out) == limit {
			break
		}
		if by(h) >= cut*best {
			out = append(out, h)
		}
	}
	return out
}

// pinpoint moves each hit from the start of its passage to the piece of it
// nearest vec.
//
// A passage is a minute of speech, and its start is up to a minute early: the
// remark about taxes it was found for may be its last sentence. The pieces are
// ten seconds or so, embedded when the file was indexed, so finding the
// nearest is one query a hit and no call to the model. Embedding them here
// instead, per search, cost half a second for three hits on a laptop GPU.
//
// The moment is right to within a piece, and the piece chosen is the one that
// says most about the query, not the one where the story starts: "talked
// about taxes" lands on 0:36, on the overpayment, rather than on 0:30, where
// the story about it begins. A bonus for pieces that share the query's words,
// a name above all, could pull it earlier; nothing has asked for it yet.
//
// A hit with no pieces to compare — found by its words alone, or in an index
// made before pieces — keeps the start and the text of its passage.
func (x *Index) pinpoint(ctx context.Context, vec []float32, hits []Hit) error {
	for i := range hits {
		hits[i].At, hits[i].Quote = hits[i].Start, hits[i].Text
	}
	if len(vec) == 0 {
		return nil
	}
	if ok, err := exists(ctx, x.db, "pieces_vec"); err != nil || !ok {
		return err
	}

	q := blob(vec)
	for i, h := range hits {
		var at int64
		var quote string
		var dist float64
		err := x.db.QueryRowContext(ctx, `
			select p.start_ms, p.text, vec_distance_cosine(v.embedding, ?) as d
			from pieces p join pieces_vec v on v.piece_id = p.id
			where p.media_id = ? and p.start_ms >= ? and p.start_ms < ?
			order by d limit 1`,
			q, h.MediaID, h.Start.Milliseconds(), h.End.Milliseconds()).Scan(&at, &quote, &dist)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return err
		}
		hits[i].At, hits[i].Quote, hits[i].Similarity = ms(at), quote, 1-dist
	}
	return nil
}

// nearest returns the ids of the n chunks closest to vec, closest first.
func (x *Index) nearest(ctx context.Context, vec []float32, n int) ([]int64, error) {
	_, dims, err := x.Model(ctx)
	if err != nil || dims == 0 {
		return nil, err // nothing indexed yet
	}
	return x.ids(ctx, `select chunk_id from chunks_vec where embedding match ? and k = ? order by distance`,
		blob(vec), n)
}

// words returns the ids of the n chunks that best match an FTS5 query.
func (x *Index) words(ctx context.Context, q string, n int) ([]int64, error) {
	return x.ids(ctx, `select rowid from chunks_fts where chunks_fts match ? order by rank limit ?`, q, n)
}

func (x *Index) ids(ctx context.Context, query string, args ...any) ([]int64, error) {
	rows, err := x.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// hits loads the chunks named by the keys of score, each with its score.
func (x *Index) hits(ctx context.Context, score map[int64]float64) ([]Hit, error) {
	args := make([]any, 0, len(score))
	for id := range score {
		args = append(args, id)
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")

	rows, err := x.db.QueryContext(ctx, `
		select c.id, m.id, m.path, m.title, c.start_ms, c.end_ms, c.text
		from chunks c join media m on m.id = c.media_id
		where c.id in (`+marks+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	hits := make([]Hit, 0, len(args))
	for rows.Next() {
		var id, start, end int64
		var h Hit
		if err := rows.Scan(&id, &h.MediaID, &h.Path, &h.Title, &start, &end, &h.Text); err != nil {
			return nil, err
		}
		h.Start, h.End, h.Score = ms(start), ms(end), score[id]
		hits = append(hits, h)
	}
	return hits, rows.Err()
}

// distinct keeps the first limit hits that do not overlap a better hit in the
// same file. Windows overlap by design, so the minute that answers a query
// usually wins twice — once in each window that holds it — and the second
// copy would only push a different answer off the list.
func distinct(hits []Hit, limit int) []Hit {
	var out []Hit
	for _, h := range hits {
		if len(out) == limit {
			break
		}
		if !slices.ContainsFunc(out, func(o Hit) bool {
			return o.MediaID == h.MediaID && o.Start < h.End && h.Start < o.End
		}) {
			out = append(out, h)
		}
	}
	return out
}

// matchQuery turns free text into an FTS5 query that matches any of its
// words.
//
// Free text cannot go to MATCH as it is: a quote, a dash or a word like NOT is
// FTS5 syntax. Each word is quoted instead, and the words are joined with OR so
// that a chunk sharing some of them is still found; bm25 ranks one sharing
// more of them, and the rarer ones, higher.
//
// FTS5 has no Russian stemmer, and Russian inflects: "налоги" is "налогов" and
// "налогами" in the next sentence, "Москва" is "в Москве". So a word loses what
// is likely its ending and matches as a prefix; see term. It is crude, and it is
// enough: the vector half of the search is what understands meaning, this half
// only has to catch names and terms.
func matchQuery(q string) string {
	words := strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r)
	})

	var terms []string
	for _, w := range words {
		t := term(w)
		if !slices.Contains(terms, t) {
			terms = append(terms, t)
		}
	}
	return strings.Join(terms, " OR ")
}

// term is one word of a query as FTS5 should match it. A word of three
// letters or fewer, or a number, matches whole. A word of four or five loses
// its last two letters, a longer one its last three but keeps four: Russian
// endings run to three letters ("налог-ами"), and a stem cut shorter than four
// matches half the vocabulary.
func term(w string) string {
	r := []rune(w)
	if len(r) < 4 || strings.IndexFunc(w, unicode.IsLetter) < 0 {
		return `"` + w + `"`
	}
	n := max(3, len(r)-2)
	if len(r) >= 6 {
		n = max(4, len(r)-3)
	}
	return `"` + string(r[:n]) + `"*`
}
