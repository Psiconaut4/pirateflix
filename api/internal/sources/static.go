package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
)

// Static é um provedor alimentado por um arquivo JSON mantido à mão: a forma mais simples de
// "adicionar fontes manualmente" (plan.md, 10.1) e de testar o resto do sistema sem depender
// de nenhum indexador externo. Cada entrada é uma Source mais o tmdb_id ao qual pertence.
type Static struct {
	name    string
	entries []StaticEntry
}

type StaticEntry struct {
	TMDBID  int `json:"tmdb_id"`
	Season  int `json:"season,omitempty"`
	Episode int `json:"episode,omitempty"`
	Source
}

func NewStatic(name string, entries []StaticEntry) *Static {
	return &Static{name: name, entries: entries}
}

func NewStaticFromFile(name, path string) (*Static, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var entries []StaticEntry
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return NewStatic(name, entries), nil
}

func (s *Static) Name() string { return s.name }

func (s *Static) Search(ctx context.Context, q Query) ([]Source, error) {
	if q.TMDBID == 0 {
		return nil, nil // este provedor só conhece tmdb_id
	}
	var out []Source
	for _, e := range s.entries {
		if e.TMDBID != q.TMDBID || e.Season != q.Season || e.Episode != q.Episode {
			continue
		}
		out = append(out, e.Source)
	}
	return out, ctx.Err()
}
