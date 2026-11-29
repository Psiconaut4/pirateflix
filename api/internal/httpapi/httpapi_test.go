package httpapi

import (
	"net/http"
	"testing"

	"p4stream/api/internal/catalog"
	"p4stream/api/internal/db"
)

func TestIsCompleted(t *testing.T) {
	cases := []struct {
		pos, dur int
		want     bool
	}{
		{0, 0, false}, {100, 0, false}, {89, 100, false}, {90, 100, true}, {100, 100, true}, {5400, 6000, true}, {5399, 6000, false},
	}
	for _, c := range cases {
		if got := isCompleted(c.pos, c.dur); got != c.want {
			t.Errorf("isCompleted(%d,%d)=%v, esperado %v", c.pos, c.dur, got, c.want)
		}
	}
}

func TestNextEpisode(t *testing.T) {
	seasons := []catalog.SeasonSummary{
		{Number: 1, EpisodeCount: 10}, {Number: 2, EpisodeCount: 8}, {Number: 4, EpisodeCount: 6}, // 3 não existe
	}
	cases := []struct {
		s, e   int
		ns, ne int
		ok     bool
	}{
		{1, 3, 1, 4, true},
		{1, 10, 2, 1, true}, // virada de temporada
		{2, 8, 4, 1, true},  // pula temporada ausente
		{4, 6, 0, 0, false}, // fim da série
		{4, 1, 4, 2, true},
		{9, 1, 0, 0, false}, // temporada desconhecida e sem seguinte
	}
	for _, c := range cases {
		ns, ne, ok := nextEpisode(seasons, c.s, c.e)
		if ok != c.ok || ns != c.ns || ne != c.ne {
			t.Errorf("nextEpisode(S%dE%d)=(%d,%d,%v), esperado (%d,%d,%v)", c.s, c.e, ns, ne, ok, c.ns, c.ne, c.ok)
		}
	}
}

func str(s string) *string { return &s }
func boo(b bool) *bool     { return &b }

func TestApplyPrefs(t *testing.T) {
	cur := db.Prefs{AudioLang: "pt-br", SubtitleLang: "pt-br", AutoSubtitle: true, SubtitleSize: "medium", Quality: "auto"}

	got, err := applyPrefs(cur, prefsPatch{AudioLang: str("en"), Quality: str("light"), AutoSubtitle: boo(false)})
	if err != nil {
		t.Fatal(err)
	}
	if got.AudioLang != "en" || got.Quality != "light" || got.AutoSubtitle || got.SubtitleLang != "pt-br" || got.SubtitleSize != "medium" {
		t.Errorf("patch parcial errado: %+v", got)
	}

	bad := []prefsPatch{
		{AudioLang: str("fr")}, {SubtitleLang: str("")}, {SubtitleSize: str("huge")}, {Quality: str("ultra")},
	}
	for i, p := range bad {
		if _, err := applyPrefs(cur, p); err == nil {
			t.Errorf("caso %d: valor inválido deveria ser recusado", i)
		}
	}
}

func TestValidacoes(t *testing.T) {
	for _, u := range []string{"ana", "Maria Silva", "joao.pedro-2", "José"} {
		if !validUsername(u) {
			t.Errorf("%q deveria ser válido", u)
		}
	}
	for _, u := range []string{"", "ab", " ana", "ana ", "a;b", "um-nome-de-usuario-muito-muito-longo-123", "x@y.com"} {
		if validUsername(u) {
			t.Errorf("%q deveria ser inválido", u)
		}
	}
	if validPassword("curta") || !validPassword("oitochars") {
		t.Error("tamanho mínimo da senha")
	}
}

func TestClientIP(t *testing.T) {
	mk := func(xff, remote string) *http.Request {
		r, _ := http.NewRequest("GET", "/", nil)
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		r.RemoteAddr = remote
		return r
	}
	// 2 proxies (Coolify + nginx): "cliente, proxy1" -> cliente; entradas falsificadas à esquerda são ignoradas
	if got := clientIP(mk("9.9.9.9, 203.0.113.7, 10.0.0.2", "172.18.0.5:4000"), 2); got != "203.0.113.7" {
		t.Errorf("2 hops: %q", got)
	}
	if got := clientIP(mk("203.0.113.7", "172.18.0.5:4000"), 2); got != "203.0.113.7" {
		t.Errorf("cadeia curta: %q", got)
	}
	if got := clientIP(mk("203.0.113.7", "172.18.0.5:4000"), 1); got != "203.0.113.7" {
		t.Errorf("1 hop: %q", got)
	}
	// sem proxy confiável: usa o endereço da conexão
	if got := clientIP(mk("6.6.6.6", "198.51.100.9:5555"), 0); got != "198.51.100.9" {
		t.Errorf("0 hops: %q", got)
	}
	if got := clientIP(mk("", "198.51.100.9:5555"), 2); got != "198.51.100.9" {
		t.Errorf("sem XFF: %q", got)
	}
}

func TestBuildRef(t *testing.T) {
	one, two := 1, 2
	zero := 0
	if _, ok := buildRef("movie", 10, nil, nil, true); !ok {
		t.Error("filme não precisa de temporada/episódio")
	}
	if _, ok := buildRef("tv", 10, &one, nil, true); ok {
		t.Error("série para tocar precisa de episódio")
	}
	if _, ok := buildRef("tv", 10, &one, &zero, true); ok {
		t.Error("episódio 0 não serve para tocar")
	}
	if r, ok := buildRef("tv", 10, &one, &two, true); !ok || r.Season != 1 || r.Episode != 2 {
		t.Errorf("série válida: %+v %v", r, ok)
	}
	if _, ok := buildRef("tv", 10, nil, nil, false); ok {
		t.Error("série sempre precisa de temporada")
	}
	if _, ok := buildRef("tv", 10, &zero, nil, false); ok {
		t.Error("temporada 0 (especiais) é ignorada")
	}
	if _, ok := buildRef("anime", 10, nil, nil, false); ok {
		t.Error("tipo inválido")
	}
}
