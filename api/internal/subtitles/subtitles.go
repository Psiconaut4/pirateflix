// Package subtitles define o SubtitleProvider do plan.md (seção 10.2) e a cadeia de preferência:
// 1) legendas no próprio torrent, 2) embutidas em MKV (ffmpeg), 3) OpenSubtitles,
// 4) fallback futuro. Os provedores concretos entram depois, sem mudar esta interface.
package subtitles

import (
	"context"
	"fmt"
	"strings"
)

// Query: a busca externa é por ID (TMDB/IMDb); legendas do torrent usam InfoHash + arquivo.
type Query struct {
	TMDBID   int
	IMDbID   string
	InfoHash string // quando conhecido, permite os provedores que olham dentro do torrent
	Lang     string // ex.: "pt-br"
}

// Subtitle é uma legenda disponível. A api só repassa a referência; a entrega em WebVTT é
// responsabilidade de quem serve o arquivo (no caso do torrent, o streamer: GET /subs/{ih}).
type Subtitle struct {
	Provider string `json:"provider"`
	Lang     string `json:"lang"`
	Format   string `json:"format"` // formato de origem: srt, ass, webvtt
	// Ref identifica a legenda dentro do provedor (índice do arquivo no torrent, id externo...).
	Ref string `json:"ref"`
}

type Provider interface {
	Name() string
	Find(ctx context.Context, q Query) ([]Subtitle, error)
}

// Chain consulta os provedores na ordem de preferência e para no primeiro que devolver algo
// para o idioma pedido. Um provedor que falha é registrado e a cadeia segue para o próximo.
type Chain struct {
	providers []Provider
}

func NewChain(providers ...Provider) *Chain { return &Chain{providers: providers} }

func (c *Chain) Find(ctx context.Context, q Query) ([]Subtitle, map[string]error) {
	q.Lang = strings.ToLower(q.Lang)
	errs := map[string]error{}
	for _, p := range c.providers {
		if ctx.Err() != nil {
			errs["chain"] = ctx.Err()
			break
		}
		subs, err := safeFind(ctx, p, q)
		if err != nil {
			errs[p.Name()] = err
			continue
		}
		var match []Subtitle
		for _, s := range subs {
			if q.Lang == "" || strings.EqualFold(s.Lang, q.Lang) {
				match = append(match, s)
			}
		}
		if len(match) > 0 {
			return match, nilIfEmpty(errs)
		}
	}
	return nil, nilIfEmpty(errs)
}

func safeFind(ctx context.Context, p Provider, q Query) (subs []Subtitle, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("pânico no provedor: %v", r)
		}
	}()
	return p.Find(ctx, q)
}

func nilIfEmpty(m map[string]error) map[string]error {
	if len(m) == 0 {
		return nil
	}
	return m
}
