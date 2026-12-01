package translate

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
)

// State は、DeepL側(用語集・スタイルルール)に反映済みの内容。データベース(設定)にJSONで保存する。
type State struct {
	GlossaryID string `json:"glossary_id,omitempty"`
	// Counts は、言語ごとの、用語集に入っている用語の数。
	Counts map[string]int `json:"counts,omitempty"`
	// StyleIDs は、言語ごとの、スタイルルールのID。StyleCounts はその指示の数。
	StyleIDs    map[string]string `json:"style_ids,omitempty"`
	StyleCounts map[string]int    `json:"style_counts,omitempty"`
	// RulesVersion は、このとき反映したルールの版。
	RulesVersion int64     `json:"rules_version"`
	SyncedAt     time.Time `json:"synced_at"`
	// Errors は、反映に失敗した内容(空なら、すべて反映済み)。
	Errors []string `json:"errors,omitempty"`
	// StyleSkipped は、スタイルルール(カスタムルール)が無効の設定のため、指示を反映していないこと。
	StyleSkipped bool `json:"style_skipped,omitempty"`
}

// OK は、すべて反映済みか。
func (s State) OK() bool { return len(s.Errors) == 0 }

// Resources は、言語ごとの用語集ID・スタイルルールID(使えるものだけ)。
func (s State) Resources(lang string) (glossaryID, styleID string) {
	if s.GlossaryID != "" && s.Counts[lang] > 0 {
		glossaryID = s.GlossaryID
	}
	return glossaryID, s.StyleIDs[lang]
}

// GlossaryAPI は、用語集・スタイルルールを管理するDeepL APIの操作。
type GlossaryAPI interface {
	CreateGlossary(ctx context.Context, name string, dicts map[string]string) (string, error)
	PutDictionary(ctx context.Context, glossaryID, lang, entries string) error
	DeleteDictionary(ctx context.Context, glossaryID, lang string) error
	DeleteGlossary(ctx context.Context, glossaryID string) error
	CreateStyleRule(ctx context.Context, lang, name string, ins []Instruction) (string, error)
	DeleteStyleRule(ctx context.Context, styleID string) error
}

func isNotFound(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Status == 404
}

// termTSV は、用語をDeepLの辞書の形(原語<TAB>訳 を改行で区切る)にする。同じ原語は先のものだけを使う。
func termTSV(rules []Rule) (string, int) {
	seen := map[string]bool{}
	var lines []string
	for _, r := range rules {
		if seen[r.Source] {
			continue
		}
		seen[r.Source] = true
		lines = append(lines, r.Source+"\t"+r.Target)
	}
	sort.Strings(lines)
	return strings.Join(lines, "\n"), len(lines)
}

// Sync は、ルール rs の内容をDeepLへ反映し、新しい状態を返す(prev は前回の状態)。
// 一部が失敗しても、できた分は反映し、失敗は State.Errors に入れる(次の機会にやり直せる)。
func Sync(ctx context.Context, api GlossaryAPI, rs *RuleSet, prev State, styleEnabled bool) State {
	next := State{
		GlossaryID:   prev.GlossaryID,
		Counts:       map[string]int{},
		StyleIDs:     map[string]string{},
		StyleCounts:  map[string]int{},
		RulesVersion: rs.Version,
		SyncedAt:     time.Now(),
		StyleSkipped: !styleEnabled,
	}
	fail := func(msg string, err error) { next.Errors = append(next.Errors, msg+": "+err.Error()) }

	// ---- 用語集 ----
	want := map[string]string{}
	wantCount := map[string]int{}
	total := 0
	for _, lang := range TargetCodes() {
		tsv, n := termTSV(rs.Terms(lang))
		if n > 0 {
			want[lang], wantCount[lang] = tsv, n
			total += n
		}
	}
	switch {
	case total == 0:
		if prev.GlossaryID != "" {
			if err := api.DeleteGlossary(ctx, prev.GlossaryID); err != nil && !isNotFound(err) {
				fail("用語集の削除", err)
				next.Counts = copyCounts(prev.Counts) // 削除できなかったので、前回のまま
			} else {
				next.GlossaryID = ""
			}
		}
	case prev.GlossaryID == "":
		id, err := api.CreateGlossary(ctx, "flea-market-terms", want)
		if err != nil {
			fail("用語集の作成", err)
		} else {
			next.GlossaryID, next.Counts = id, wantCount
		}
	default:
		recreate := false
		for _, lang := range TargetCodes() {
			if tsv, ok := want[lang]; ok {
				if err := api.PutDictionary(ctx, prev.GlossaryID, lang, tsv); err != nil {
					if isNotFound(err) {
						recreate = true // DeepL側で用語集が消されていた
						break
					}
					fail("用語集の更新("+lang+")", err)
					next.Counts[lang] = prev.Counts[lang]
					continue
				}
				next.Counts[lang] = wantCount[lang]
			} else if prev.Counts[lang] > 0 {
				if err := api.DeleteDictionary(ctx, prev.GlossaryID, lang); err != nil && !isNotFound(err) {
					fail("用語集の更新("+lang+")", err)
					next.Counts[lang] = prev.Counts[lang]
				}
			}
		}
		if recreate {
			next.Counts = map[string]int{}
			next.Errors = nil
			id, err := api.CreateGlossary(ctx, "flea-market-terms", want)
			if err != nil {
				fail("用語集の作成", err)
				next.GlossaryID = ""
			} else {
				next.GlossaryID, next.Counts = id, wantCount
			}
		}
	}

	// ---- カスタムルール(スタイルルール。有料プランのみ) ----
	if !styleEnabled {
		return next
	}
	for _, lang := range TargetCodes() {
		ins := rs.Instructions(lang)
		if old := prev.StyleIDs[lang]; old != "" {
			if err := api.DeleteStyleRule(ctx, old); err != nil && !isNotFound(err) {
				fail("カスタムルールの削除("+lang+")", err)
				next.StyleIDs[lang], next.StyleCounts[lang] = old, prev.StyleCounts[lang]
				continue // 古いものが残っているので、作り直さない(次の機会に)
			}
		}
		if len(ins) == 0 {
			continue
		}
		list := make([]Instruction, 0, len(ins))
		for _, r := range ins {
			list = append(list, Instruction{Label: r.Source, Prompt: r.Target})
		}
		id, err := api.CreateStyleRule(ctx, lang, "flea-market-"+lang, list)
		if err != nil {
			fail("カスタムルールの作成("+lang+")", err)
			continue
		}
		next.StyleIDs[lang], next.StyleCounts[lang] = id, len(list)
	}
	return next
}

func copyCounts(m map[string]int) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
