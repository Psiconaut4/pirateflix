package sources

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeQBit imita os endpoints /api/v2 usados pelo provedor.
type fakeQBit struct {
	mu          sync.Mutex
	calls       []string
	pattern     string
	plugins     string
	category    string
	resultsHits int
	results     []map[string]any
	login204    bool // simula o qBittorrent 5.x: login ok = 204 sem corpo; falha = 401
}

func (f *fakeQBit) handler(user, pass string) http.Handler {
	mux := http.NewServeMux()
	rec := func(name string) { f.mu.Lock(); f.calls = append(f.calls, name); f.mu.Unlock() }

	mux.HandleFunc("POST /api/v2/auth/login", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		rec("login")
		if r.PostFormValue("username") != user || r.PostFormValue("password") != pass {
			if f.login204 {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte("Fails."))
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "SID", Value: "abc", Path: "/"})
		if f.login204 {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = w.Write([]byte("Ok."))
	})
	mux.HandleFunc("POST /api/v2/search/start", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		rec("start")
		// Com login configurado exige a sessão (SID); sem login simula o bypass de autenticação.
		_, noCookie := r.Cookie("SID")
		if (user != "" && noCookie != nil) || r.Header.Get("Referer") == "" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		f.mu.Lock()
		f.pattern, f.plugins, f.category = r.PostFormValue("pattern"), r.PostFormValue("plugins"), r.PostFormValue("category")
		f.mu.Unlock()
		_, _ = w.Write([]byte(`{"id":42}`))
	})
	mux.HandleFunc("GET /api/v2/search/results", func(w http.ResponseWriter, r *http.Request) {
		rec("results")
		f.mu.Lock()
		f.resultsHits++
		hits := f.resultsHits
		f.mu.Unlock()
		status := "Running"
		if hits >= 2 {
			status = "Stopped"
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": f.results, "status": status, "total": len(f.results)})
	})
	mux.HandleFunc("POST /api/v2/search/stop", func(w http.ResponseWriter, r *http.Request) { rec("stop") })
	mux.HandleFunc("POST /api/v2/search/delete", func(w http.ResponseWriter, r *http.Request) { rec("delete") })
	return mux
}

func newTestQBit(t *testing.T, f *fakeQBit, cfg QBitConfig) *QBit {
	t.Helper()
	user, pass := "", ""
	if cfg.Username != "" {
		user, pass = "admin", "segredo"
	}
	srv := httptest.NewServer(f.handler(user, pass))
	t.Cleanup(srv.Close)
	cfg.BaseURL = srv.URL
	cfg.PollInterval = 5 * time.Millisecond
	if cfg.SearchTimeout == 0 {
		cfg.SearchTimeout = 2 * time.Second
	}
	q, err := NewQBit(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestQBitSearchFiltersAndNormalizes(t *testing.T) {
	hexHash := strings.Repeat("ab", 20)
	raw, _ := hex.DecodeString(hexHash)
	b32 := base32.StdEncoding.EncodeToString(raw) // 20 bytes -> 32 caracteres

	f := &fakeQBit{results: []map[string]any{
		{"fileName": "Sintel.2010.1080p.BluRay.x265.DUBLADO.mkv", "fileSize": 1000, "nbSeeders": 20,
			"fileUrl": "magnet:?xt=urn:btih:" + strings.ToUpper(strings.Repeat("c", 40)) + "&dn=x"},
		{"fileName": "Sintel 2 2030 720p", "fileSize": 5, "nbSeeders": 99,
			"fileUrl": "magnet:?xt=urn:btih:" + strings.Repeat("d", 40)}, // ano errado
		{"fileName": "Sintel.2010.720p.mkv", "fileSize": 5, "nbSeeders": 99,
			"fileUrl": "https://exemplo.invalid/x.torrent"}, // sem magnet: ignorado
		{"fileName": "Sintel 2010 480p", "fileSize": -1, "nbSeeders": 3,
			"fileUrl": "magnet:?xt=urn:btih:" + b32}, // base32
		{"fileName": "Outro Filme 2010", "fileSize": 5, "nbSeeders": 99,
			"fileUrl": "magnet:?xt=urn:btih:" + strings.Repeat("e", 40)}, // outro título
	}}
	q := newTestQBit(t, f, QBitConfig{Username: "admin", Password: "segredo", Plugins: "pluginA|pluginB"})

	got, err := q.Search(context.Background(), Query{TMDBID: 1, Type: "movie", Title: "Sintel", Year: 2010})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("esperava 2 fontes, veio %d: %+v", len(got), got)
	}
	first := got[0]
	if first.InfoHash != strings.Repeat("c", 40) || first.Seeds != 20 || first.Quality != Quality1080p ||
		first.Codec != "hevc" || len(first.AudioLangs) != 1 || first.AudioLangs[0] != "pt-br" {
		t.Errorf("normalização errada: %+v", first)
	}
	if got[1].InfoHash != hexHash || got[1].SizeBytes != 0 || got[1].Quality != Quality480p {
		t.Errorf("magnet base32 / tamanho desconhecido tratados errado: %+v", got[1])
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pattern != "Sintel 2010" || f.plugins != "pluginA|pluginB" || f.category != "movies" {
		t.Errorf("parâmetros de busca: pattern=%q plugins=%q category=%q", f.pattern, f.plugins, f.category)
	}
	n := len(f.calls)
	if n < 2 || f.calls[n-2] != "stop" || f.calls[n-1] != "delete" {
		t.Errorf("a busca precisa ser parada e apagada no fim: %v", f.calls)
	}
}

func TestQBitSeriesPatternAndMatch(t *testing.T) {
	f := &fakeQBit{results: []map[string]any{
		{"fileName": "Show.Name.S01E02.1080p.WEB", "nbSeeders": 5, "fileUrl": "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)},
		{"fileName": "Show.Name.S01E03.1080p.WEB", "nbSeeders": 5, "fileUrl": "magnet:?xt=urn:btih:" + strings.Repeat("b", 40)},
	}}
	q := newTestQBit(t, f, QBitConfig{})
	got, err := q.Search(context.Background(), Query{Type: "series", Title: "Show Name", Season: 1, Episode: 2, TMDBID: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].InfoHash != strings.Repeat("a", 40) {
		t.Fatalf("só o episódio pedido deve passar: %+v", got)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pattern != "Show Name S01E02" || f.category != "tv" {
		t.Errorf("pattern=%q category=%q", f.pattern, f.category)
	}
}

func TestQBitLoginFailureDoesNotLeakPassword(t *testing.T) {
	q := newTestQBit(t, &fakeQBit{}, QBitConfig{Username: "admin", Password: "errada-123"})
	_, err := q.Search(context.Background(), Query{TMDBID: 1, Title: "Sintel"})
	if err == nil {
		t.Fatal("login com senha errada deveria falhar")
	}
	if strings.Contains(err.Error(), "errada-123") {
		t.Fatalf("a senha apareceu no erro: %v", err)
	}
}

// Só o título é obrigatório: sem tipo e sem ano a categoria é "all" e o padrão é só o título.
func TestQBitOnlyTitleRequired(t *testing.T) {
	f := &fakeQBit{results: []map[string]any{
		{"fileName": "Mr.Robot.S01E01.1080p", "nbSeeders": 4, "fileUrl": "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)},
		{"fileName": "Mr Robot 2015 720p", "nbSeeders": 2, "fileUrl": "magnet:?xt=urn:btih:" + strings.Repeat("b", 40)},
	}}
	q := newTestQBit(t, f, QBitConfig{})
	got, err := q.Search(context.Background(), Query{Title: "Mr Robot"})
	if err != nil || len(got) != 2 {
		t.Fatalf("sem ano e sem tipo deve aceitar as duas: got=%d err=%v", len(got), err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pattern != "Mr Robot" || f.category != "all" {
		t.Errorf("pattern=%q category=%q (esperado \"Mr Robot\" / all)", f.pattern, f.category)
	}
}

// Se só vierem links .torrent (sem magnet), o motivo precisa aparecer em vez de "sem resultados".
func TestQBitOnlyTorrentLinksReportsReason(t *testing.T) {
	f := &fakeQBit{results: []map[string]any{
		{"fileName": "Sintel.2010", "nbSeeders": 4, "fileUrl": "https://exemplo.invalid/a.torrent"},
	}}
	q := newTestQBit(t, f, QBitConfig{})
	got, err := q.Search(context.Background(), Query{Title: "Sintel"})
	if len(got) != 0 || err == nil || !strings.Contains(err.Error(), "sem magnet") {
		t.Fatalf("esperava erro explicando o descarte: got=%v err=%v", got, err)
	}
}

// Caso real: o usuário digita "american pie dublado" e as releases são "American Pie 2 (2001)
// BDRip 720p dublado - X". O título não aparece em sequência no nome; as PALAVRAS, sim.
func TestQBitMatchesWordsInAnyOrder(t *testing.T) {
	mag := func(c string) string { return "magnet:?xt=urn:btih:" + strings.Repeat(c, 40) }
	f := &fakeQBit{results: []map[string]any{
		{"fileName": "American Pie 2 (2001) BDRip 720p dublado - Gilkerberus", "nbSeeders": 5, "fileUrl": mag("a")},
		{"fileName": "American Pie - O Reencontro (2012) bluray 720p dublado - derew", "nbSeeders": 1, "fileUrl": mag("b")},
		{"fileName": "American Pie 2 (2001) BDRip 720p legendado", "nbSeeders": 9, "fileUrl": mag("c")}, // sem "dublado": a palavra foi pedida
		{"fileName": "American Beauty 1999 dublado", "nbSeeders": 7, "fileUrl": mag("d")},               // outro filme
	}}
	q := newTestQBit(t, f, QBitConfig{})
	got, err := q.Search(context.Background(), Query{Title: "american pie dublado"})
	if err != nil || len(got) != 2 {
		t.Fatalf("esperava as 2 releases dubladas de American Pie: got=%d err=%v", len(got), err)
	}
}

// O filtro de áudio pt-br acrescenta "dublado" à BUSCA, mas não passa a exigi-lo do título.
func TestQBitAudioHintAddsDubladoToSearchOnly(t *testing.T) {
	mag := func(c string) string { return "magnet:?xt=urn:btih:" + strings.Repeat(c, 40) }
	f := &fakeQBit{results: []map[string]any{
		{"fileName": "American Pie 2 (2001) BDRip 720p dublado", "nbSeeders": 5, "fileUrl": mag("a")},
		{"fileName": "American Pie 1999 1080p", "nbSeeders": 3, "fileUrl": mag("b")}, // sem a palavra dublado
	}}
	q := newTestQBit(t, f, QBitConfig{})
	got, err := q.Search(context.Background(), Query{Title: "American Pie", AudioHint: "pt-br"})
	if err != nil || len(got) != 2 {
		t.Fatalf("o título é só 'American Pie': ambas devem passar. got=%d err=%v", len(got), err)
	}
	f.mu.Lock()
	if f.pattern != "American Pie dublado" {
		t.Errorf("pattern=%q; esperava 'American Pie dublado'", f.pattern)
	}
	f.mu.Unlock()

	// sem o filtro, o texto da busca não muda; e se o usuário já digitou "dublado", não duplica
	f2 := &fakeQBit{results: nil}
	q2 := newTestQBit(t, f2, QBitConfig{})
	_, _ = q2.Search(context.Background(), Query{Title: "American Pie"})
	_, _ = q2.Search(context.Background(), Query{Title: "american pie dublado", AudioHint: "pt-br"})
	f2.mu.Lock()
	defer f2.mu.Unlock()
	if f2.pattern != "american pie dublado" {
		t.Errorf("não deveria duplicar 'dublado': %q", f2.pattern)
	}
}

// Linha de erro de plugin (seeds -1, sem magnet) vira AVISO, não "resultado descartado".
func TestQBitPluginErrorRowsBecomeWarnings(t *testing.T) {
	f := &fakeQBit{results: []map[string]any{
		{"fileName": "Jackett: api key error! Configuration file: '/config/x.json'", "nbSeeders": -1, "fileUrl": "http://127.0.0.1:9117/x"},
		{"fileName": "Sintel.2010.1080p", "nbSeeders": 8, "fileUrl": "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)},
	}}
	q := newTestQBit(t, f, QBitConfig{})
	got, warns, err := q.SearchWithWarnings(context.Background(), Query{Title: "Sintel"})
	if err != nil || len(got) != 1 {
		t.Fatalf("a fonte válida deve passar: got=%d err=%v", len(got), err)
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "Jackett") {
		t.Errorf("deveria avisar do plugin: %v", warns)
	}

	// só mensagens de erro: nenhuma fonte e SEM o erro genérico de ".torrent"
	f2 := &fakeQBit{results: []map[string]any{
		{"fileName": "Prowlarr: API key is not configured", "nbSeeders": -1, "fileUrl": "http://127.0.0.1:9696"},
	}}
	got, warns, err = newTestQBit(t, f2, QBitConfig{}).SearchWithWarnings(context.Background(), Query{Title: "Sintel"})
	if err != nil || len(got) != 0 || len(warns) != 1 {
		t.Errorf("só aviso: got=%d warns=%v err=%v", len(got), warns, err)
	}
}

// O AudioHint muda o texto da busca, então não pode compartilhar cache com a busca sem ele.
func TestAggregatorCacheKeySeparatesAudioHint(t *testing.T) {
	p := &fakeProvider{name: "p", srcs: []Source{{InfoHash: h("a"), Seeds: 5}}}
	agg := NewAggregator(Config{}, p)
	agg.Search(context.Background(), Query{TMDBID: 1})
	if res := agg.Search(context.Background(), Query{TMDBID: 1, AudioHint: "pt-br"}); res.Cached || p.calls != 2 {
		t.Fatalf("pt-br não pode reaproveitar o cache da busca sem filtro (cached=%v calls=%d)", res.Cached, p.calls)
	}
}

// Avisos de um provedor chegam ao Result, inclusive vindos do cache.
type warnFake struct{ fakeProvider }

func (w *warnFake) SearchWithWarnings(ctx context.Context, q Query) ([]Source, []string, error) {
	s, err := w.Search(ctx, q)
	return s, []string{"plugin X sem chave"}, err
}

func TestAggregatorPassesWarnings(t *testing.T) {
	w := &warnFake{fakeProvider{name: "w", srcs: []Source{{InfoHash: h("a"), Seeds: 1}}}}
	agg := NewAggregator(Config{}, w)
	for i, want := range []bool{false, true} {
		res := agg.Search(context.Background(), Query{TMDBID: 1})
		if len(res.Warnings["w"]) != 1 || res.Cached != want {
			t.Fatalf("busca %d: warnings=%v cached=%v", i, res.Warnings, res.Cached)
		}
	}
}

// qBittorrent 5.x responde 204 (sem corpo) ao login bem-sucedido e 401 à falha.
func TestQBitLogin204(t *testing.T) {
	f := &fakeQBit{login204: true, results: []map[string]any{
		{"fileName": "Sintel.2010.1080p", "nbSeeders": 8, "fileUrl": "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)},
	}}
	q := newTestQBit(t, f, QBitConfig{Username: "admin", Password: "segredo"})
	got, err := q.Search(context.Background(), Query{TMDBID: 1, Type: "movie", Title: "Sintel", Year: 2010})
	if err != nil || len(got) != 1 {
		t.Fatalf("login 204 deveria ser aceito: got=%v err=%v", got, err)
	}

	bad := newTestQBit(t, &fakeQBit{login204: true}, QBitConfig{Username: "admin", Password: "errada"})
	if _, err := bad.Search(context.Background(), Query{TMDBID: 1, Title: "Sintel"}); err == nil ||
		!strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "errada") {
		t.Fatalf("senha errada deve falhar com 401 e sem vazar a senha: %v", err)
	}
}

func TestQBitWithoutTitleReturnsNothing(t *testing.T) {
	f := &fakeQBit{}
	q := newTestQBit(t, f, QBitConfig{})
	got, err := q.Search(context.Background(), Query{TMDBID: 1})
	if err != nil || got != nil {
		t.Fatalf("sem título não há busca: got=%v err=%v", got, err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("não deveria chamar o qBittorrent: %v", f.calls)
	}
}

func TestQBitWorksThroughAggregator(t *testing.T) {
	f := &fakeQBit{results: []map[string]any{
		{"fileName": "Sintel.2010.1080p", "nbSeeders": 8, "fileUrl": "magnet:?xt=urn:btih:" + strings.Repeat("a", 40)},
	}}
	q := newTestQBit(t, f, QBitConfig{})
	if q.Timeout() <= 5*time.Second-time.Second {
		t.Fatalf("o provedor deve declarar timeout próprio: %v", q.Timeout())
	}
	agg := NewAggregator(Config{ProviderTimeout: time.Second}, q)
	res := agg.Search(context.Background(), Query{TMDBID: 1, Type: "movie", Title: "Sintel", Year: 2010})
	if len(res.Errors) != 0 || len(res.Sources) != 1 {
		t.Fatalf("errors=%v sources=%+v", res.Errors, res.Sources)
	}
}

func TestMagnetInfoHash(t *testing.T) {
	good := strings.Repeat("a", 40)
	cases := map[string]string{
		"magnet:?xt=urn:btih:" + good:                       good,
		"magnet:?dn=x&xt=urn:btih:" + strings.ToUpper(good): good,
		"magnet:?xt=urn:btih:curto":                         "",
		"https://x.invalid/a.torrent":                       "",
		"":                                                  "",
	}
	for in, want := range cases {
		if got := magnetInfoHash(in); got != want {
			t.Errorf("magnetInfoHash(%q) = %q, queria %q", in, got, want)
		}
	}
}
