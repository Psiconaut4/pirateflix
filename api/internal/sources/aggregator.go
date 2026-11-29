package sources

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Config usa os valores iniciais do plan.md, ainda a validar em testes reais.
type Config struct {
	ProviderTimeout time.Duration // plano: ~5 s (a validar)
	CacheTTL        time.Duration // plano: "a definir"; 10 min é só ponto de partida
}

func (c Config) withDefaults() Config {
	if c.ProviderTimeout <= 0 {
		c.ProviderTimeout = 5 * time.Second
	}
	if c.CacheTTL <= 0 {
		c.CacheTTL = 10 * time.Minute
	}
	return c
}

var ErrNoID = errors.New("informe tmdb_id ou imdb_id: a busca é sempre por ID")

type Result struct {
	Sources []Source
	Errors  map[string]error // provedor -> falha (timeout, erro, pânico); os demais seguem valendo
	// Warnings: avisos que não impedem a busca (ex.: um plugin do qBittorrent sem chave de API).
	// O texto vem de terceiros: só exibir como texto.
	Warnings map[string][]string
	Cached   bool
}

// WarnProvider é opcional: o provedor devolve, junto com as fontes, avisos para o usuário.
type WarnProvider interface {
	SearchWithWarnings(ctx context.Context, q Query) ([]Source, []string, error)
}

type Aggregator struct {
	providers []Provider
	cfg       Config
	now       func() time.Time

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	at       time.Time
	sources  []Source // normalizadas e deduplicadas, sem ordem: o ranking depende da consulta
	warnings map[string][]string
}

func NewAggregator(cfg Config, providers ...Provider) *Aggregator {
	return &Aggregator{
		providers: providers,
		cfg:       cfg.withDefaults(),
		now:       time.Now,
		cache:     map[string]cacheEntry{},
	}
}

// cacheKey inclui o AudioHint: ele muda o TEXTO da busca ("dublado"), então muda o resultado.
// (PreferredLangs só reordena, por isso não entra.)
func (q Query) cacheKey() string {
	return fmt.Sprintf("%s|%d|%s|%d|%d|%s", q.Type, q.TMDBID, q.IMDbID, q.Season, q.Episode, q.AudioHint)
}

// Search consulta todos os provedores em paralelo, cada um com seu timeout. A falha de um
// provedor (erro, timeout ou pânico) nunca derruba a busca.
func (a *Aggregator) Search(ctx context.Context, q Query) Result {
	if q.TMDBID == 0 && q.IMDbID == "" {
		return Result{Errors: map[string]error{"aggregator": ErrNoID}}
	}
	key := q.cacheKey()

	a.mu.Lock()
	if e, ok := a.cache[key]; ok && a.now().Sub(e.at) < a.cfg.CacheTTL {
		out := cloneSources(e.sources)
		a.mu.Unlock()
		rank(out, q.PreferredLangs)
		return Result{Sources: out, Cached: true, Warnings: e.warnings}
	}
	a.mu.Unlock()

	type reply struct {
		name  string
		srcs  []Source
		warns []string
		err   error
	}
	replies := make(chan reply, len(a.providers))
	for _, p := range a.providers {
		go func(p Provider) {
			srcs, warns, err := a.runProvider(ctx, p, q)
			replies <- reply{p.Name(), srcs, warns, err}
		}(p)
	}

	merged := map[string]Source{}
	errs := map[string]error{}
	warnings := map[string][]string{}
	for range a.providers {
		r := <-replies
		if len(r.warns) > 0 {
			warnings[r.name] = r.warns
		}
		if r.err != nil {
			errs[r.name] = r.err
			continue
		}
		for _, s := range r.srcs {
			if !s.normalize(r.name) {
				continue
			}
			s.Risk, s.RiskReasons = assessRelease(s.Title, s.SizeBytes)
			if cur, dup := merged[s.InfoHash]; dup {
				merged[s.InfoHash] = mergeDuplicate(cur, s)
			} else {
				merged[s.InfoHash] = s
			}
		}
	}

	list := make([]Source, 0, len(merged))
	for _, s := range merged {
		list = append(list, s)
	}

	// Resultado parcial (algum provedor falhou) não vai para o cache: a próxima abertura tenta de novo.
	if len(errs) == 0 {
		a.mu.Lock()
		a.cache[key] = cacheEntry{at: a.now(), sources: cloneSources(list), warnings: warnings}
		a.mu.Unlock()
	}

	rank(list, q.PreferredLangs)
	if len(errs) == 0 {
		errs = nil
	}
	if len(warnings) == 0 {
		warnings = nil
	}
	return Result{Sources: list, Errors: errs, Warnings: warnings}
}

// runProvider isola o provedor: timeout próprio, mesmo se ele ignorar o ctx, e recover de pânico.
func (a *Aggregator) runProvider(ctx context.Context, p Provider, q Query) ([]Source, []string, error) {
	timeout := a.cfg.ProviderTimeout
	// Provedores lentos por natureza (busca por texto via plugins) declaram o próprio timeout.
	if t, ok := p.(interface{ Timeout() time.Duration }); ok && t.Timeout() > 0 {
		timeout = t.Timeout()
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	type out struct {
		srcs  []Source
		warns []string
		err   error
	}
	ch := make(chan out, 1) // buffer: a goroutine nunca fica presa se o timeout vencer antes
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- out{err: fmt.Errorf("pânico no provedor: %v", r)}
			}
		}()
		if wp, ok := p.(WarnProvider); ok {
			s, w, err := wp.SearchWithWarnings(pctx, q)
			ch <- out{s, w, err}
			return
		}
		s, err := p.Search(pctx, q)
		ch <- out{s, nil, err}
	}()

	select {
	case o := <-ch:
		return o.srcs, o.warns, o.err
	case <-pctx.Done():
		return nil, nil, pctx.Err()
	}
}

// mergeDuplicate mantém a fonte com mais seeds e une os idiomas de áudio informados.
func mergeDuplicate(a, b Source) Source {
	keep, other := a, b
	if b.Seeds > a.Seeds {
		keep, other = b, a
	}
	seen := map[string]bool{}
	var langs []string
	for _, l := range append(append([]string{}, keep.AudioLangs...), other.AudioLangs...) {
		if l != "" && !seen[l] {
			seen[l] = true
			langs = append(langs, l)
		}
	}
	keep.AudioLangs = langs
	if keep.Quality == QualityUnknown {
		keep.Quality = other.Quality
	}
	return keep
}

func cloneSources(in []Source) []Source {
	out := make([]Source, len(in))
	for i, s := range in {
		s.AudioLangs = append([]string(nil), s.AudioLangs...)
		out[i] = s
	}
	return out
}

// rank ordena por: risco (ok antes de suspeito antes de bloqueado), idioma de áudio preferido,
// qualidade, seeds. Desempates (tamanho menor,
// depois infohash) existem só para a ordem ser determinística; a política de tamanho do
// plano ainda não foi definida.
func rank(list []Source, preferred []string) {
	pos := func(s Source) int {
		best := len(preferred) // sem correspondência fica depois de todos os preferidos
		for _, l := range s.AudioLangs {
			for i, p := range preferred {
				if l == p && i < best {
					best = i
				}
			}
		}
		return best
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		// Risco primeiro: fontes suspeitas e bloqueadas nunca ficam acima das normais.
		if ra, rb := riskRank[a.Risk], riskRank[b.Risk]; ra != rb {
			return ra < rb
		}
		if pa, pb := pos(a), pos(b); pa != pb {
			return pa < pb
		}
		if qa, qb := qualityRank[a.Quality], qualityRank[b.Quality]; qa != qb {
			return qa > qb
		}
		if a.Seeds != b.Seeds {
			return a.Seeds > b.Seeds
		}
		if a.SizeBytes != b.SizeBytes {
			return a.SizeBytes < b.SizeBytes
		}
		return a.InfoHash < b.InfoHash
	})
}
