package sources

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeProvider struct {
	name  string
	srcs  []Source
	err   error
	delay time.Duration
	boom  bool
	calls int
}

func (f *fakeProvider) Name() string { return f.name }
func (f *fakeProvider) Search(ctx context.Context, q Query) ([]Source, error) {
	f.calls++
	if f.boom {
		panic("falha simulada")
	}
	if f.delay > 0 {
		time.Sleep(f.delay) // ignora o ctx de propósito
	}
	return f.srcs, f.err
}

func h(c string) string { return strings.Repeat(c, 40) }

func TestDedupeHealthAndRank(t *testing.T) {
	a := &fakeProvider{name: "a", srcs: []Source{
		{Title: "x", InfoHash: h("a"), Seeds: 10, Quality: Quality720p, AudioLangs: []string{"en"}},
		{Title: "morto", InfoHash: h("b"), Seeds: 0},    // sem seeds: descartado
		{Title: "inválido", InfoHash: "123", Seeds: 50}, // infohash inválido: descartado
		{Title: "dublado", InfoHash: h("c"), Seeds: 3, Quality: Quality1080p, AudioLangs: []string{"PT-BR"}},
	}}
	b := &fakeProvider{name: "b", srcs: []Source{
		{Title: "x de novo", InfoHash: strings.ToUpper(h("a")), Seeds: 40, AudioLangs: []string{"pt-br"}, Quality: Quality1080p},
	}}
	agg := NewAggregator(Config{}, a, b)

	res := agg.Search(context.Background(), Query{TMDBID: 1, Type: "movie", PreferredLangs: []string{"pt-br"}})
	if len(res.Errors) != 0 {
		t.Fatalf("erros inesperados: %v", res.Errors)
	}
	if len(res.Sources) != 2 {
		t.Fatalf("esperava 2 fontes após dedupe e filtro, veio %d: %+v", len(res.Sources), res.Sources)
	}
	top := res.Sources[0]
	if top.InfoHash != h("a") || top.Seeds != 40 {
		t.Errorf("duplicata deve manter a de mais seeds: %+v", top)
	}
	if len(top.AudioLangs) != 2 {
		t.Errorf("idiomas devem ser unidos: %v", top.AudioLangs)
	}
	if !strings.HasPrefix(top.Magnet, "magnet:?xt=urn:btih:") {
		t.Errorf("magnet não gerado: %q", top.Magnet)
	}
}

func TestProviderFailuresAreIsolated(t *testing.T) {
	ok := &fakeProvider{name: "ok", srcs: []Source{{InfoHash: h("a"), Seeds: 5}}}
	bad := &fakeProvider{name: "erro", err: errors.New("fora do ar")}
	slow := &fakeProvider{name: "lento", delay: 300 * time.Millisecond}
	boom := &fakeProvider{name: "boom", boom: true}
	agg := NewAggregator(Config{ProviderTimeout: 50 * time.Millisecond}, ok, bad, slow, boom)

	start := time.Now()
	res := agg.Search(context.Background(), Query{TMDBID: 1})
	if d := time.Since(start); d > 250*time.Millisecond {
		t.Errorf("a busca esperou o provedor lento (%v)", d)
	}
	if len(res.Sources) != 1 {
		t.Errorf("a fonte do provedor saudável deve sobreviver: %+v", res.Sources)
	}
	for _, name := range []string{"erro", "lento", "boom"} {
		if res.Errors[name] == nil {
			t.Errorf("faltou o erro do provedor %q: %v", name, res.Errors)
		}
	}
}

func TestCacheSkipsPartialResultsAndRespectsTTL(t *testing.T) {
	p := &fakeProvider{name: "p", srcs: []Source{{InfoHash: h("a"), Seeds: 5}}}
	agg := NewAggregator(Config{CacheTTL: time.Minute}, p)
	now := time.Now()
	agg.now = func() time.Time { return now }

	agg.Search(context.Background(), Query{TMDBID: 1})
	res := agg.Search(context.Background(), Query{TMDBID: 1, PreferredLangs: []string{"en"}})
	if !res.Cached || p.calls != 1 {
		t.Fatalf("segunda busca deveria vir do cache (cached=%v calls=%d)", res.Cached, p.calls)
	}

	now = now.Add(2 * time.Minute)
	if res := agg.Search(context.Background(), Query{TMDBID: 1}); res.Cached || p.calls != 2 {
		t.Fatalf("cache deveria ter expirado (cached=%v calls=%d)", res.Cached, p.calls)
	}

	bad := &fakeProvider{name: "bad", err: errors.New("x")}
	agg2 := NewAggregator(Config{}, p, bad)
	agg2.Search(context.Background(), Query{TMDBID: 9})
	if res := agg2.Search(context.Background(), Query{TMDBID: 9}); res.Cached {
		t.Fatal("resultado parcial não pode ir para o cache")
	}
}

func TestSearchRequiresID(t *testing.T) {
	res := NewAggregator(Config{}).Search(context.Background(), Query{})
	if !errors.Is(res.Errors["aggregator"], ErrNoID) {
		t.Fatalf("esperava ErrNoID, veio %v", res.Errors)
	}
}

func TestStaticMatchesByTMDBAndEpisode(t *testing.T) {
	s := NewStatic("manual", []StaticEntry{
		{TMDBID: 7, Source: Source{InfoHash: h("a"), Seeds: 1}},
		{TMDBID: 7, Season: 1, Episode: 2, Source: Source{InfoHash: h("b"), Seeds: 1}},
	})
	got, _ := s.Search(context.Background(), Query{TMDBID: 7})
	if len(got) != 1 || got[0].InfoHash != h("a") {
		t.Fatalf("filme não deve casar com episódio: %+v", got)
	}
	got, _ = s.Search(context.Background(), Query{TMDBID: 7, Season: 1, Episode: 2})
	if len(got) != 1 || got[0].InfoHash != h("b") {
		t.Fatalf("episódio errado: %+v", got)
	}
}
