package sources

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

func TestParseLanguages(t *testing.T) {
	cases := []struct {
		name     string
		langs    []string
		inferred bool
	}{
		{"Filme.2020.1080p.BluRay.DUBLADO.x264", []string{"pt-br"}, false},
		{"Filme 2020 PT-BR 720p", []string{"pt-br"}, false},
		{"Filme.2020.1080p.ENG.x264", []string{"en"}, false},
		{"Filme.2020.DUBLADO.ENG.1080p", []string{"pt-br", "en"}, false},
		{"Filme.2020.1080p.DUAL.x265", []string{"pt-br", "en"}, true},
		{"Sintel.2010.1080p.WEB.H264-CLASSiCALHD", []string{"en"}, true}, // sem marca: inferido
		{"Film.2020.FRENCH.1080p", nil, false},                           // outro idioma: desconhecido
		{"Film.2020.MULTi.1080p", nil, false},
		{"Vie en rose 2007 1080p", []string{"en"}, true}, // "en" solto NÃO conta como inglês explícito
		{"Brazil 1985 1080p", []string{"en"}, true},      // "brazil" não é marca de idioma
	}
	for _, c := range cases {
		langs, inf := parseLanguages(c.name)
		if !reflect.DeepEqual(langs, c.langs) || inf != c.inferred {
			t.Errorf("%q: veio %v inferido=%v; queria %v inferido=%v", c.name, langs, inf, c.langs, c.inferred)
		}
	}
}

func TestAssessRelease(t *testing.T) {
	mb := int64(1 << 20)
	cases := []struct {
		name  string
		size  int64
		level Risk
	}{
		{"Sintel.2010.1080p.WEB.H264-CLASSiCALHD", 557 * mb, RiskOK},
		{"Filme.2020.1080p.mkv", 0, RiskOK}, // tamanho desconhecido não é motivo de suspeita
		{"Filme.2020.1080p.mkv.exe", 900 * mb, RiskBlocked},
		{"Filme 2020 Setup.msi", 900 * mb, RiskBlocked},
		{"Filme.2020.1080p.KEYGEN", 900 * mb, RiskBlocked},
		{"Filme.2020.1080p.rar", 900 * mb, RiskSuspect},
		{"Filme.2020.1080p.WEB", 5 * mb, RiskSuspect},
		{"Filme 2020 Codec Pack required", 900 * mb, RiskSuspect},
		{"The Installer 2020 1080p", 900 * mb, RiskSuspect}, // falso positivo conhecido: só pede confirmação
		{"Site www.exemplo.com Filme 2020", 900 * mb, RiskOK},
	}
	for _, c := range cases {
		got, why := assessRelease(c.name, c.size)
		if got != c.level {
			t.Errorf("%q (%d MB): veio %s (%v); queria %s", c.name, c.size/mb, got, why, c.level)
		}
		if got != RiskOK && len(why) == 0 {
			t.Errorf("%q: risco sem motivo", c.name)
		}
	}
}

func TestFilterAudio(t *testing.T) {
	list := []Source{
		{Title: "a", AudioLangs: []string{"pt-br"}},
		{Title: "b", AudioLangs: []string{"en"}, LangInferred: true},
		{Title: "c", AudioLangs: []string{"pt-br", "en"}},
		{Title: "d"}, // idioma desconhecido
	}
	titles := func(l []Source) string {
		var s []string
		for _, x := range l {
			s = append(s, x.Title)
		}
		return strings.Join(s, ",")
	}
	if got := titles(FilterAudio(list, "pt-br")); got != "a,c" {
		t.Errorf("pt-br: %s", got)
	}
	if got := titles(FilterAudio(list, "EN")); got != "b,c" {
		t.Errorf("en: %s", got)
	}
	if got := titles(FilterAudio(list, "")); got != "a,b,c,d" {
		t.Errorf("sem filtro: %s", got)
	}
}

// O agregador aplica o risco a qualquer provedor e põe suspeitos/bloqueados no fim.
func TestAggregatorAppliesRiskAndRanksItLast(t *testing.T) {
	p := &fakeProvider{name: "p", srcs: []Source{
		{Title: "Filme.2020.1080p.mkv.exe", InfoHash: h("a"), Seeds: 500, Quality: Quality2160p},
		{Title: "Filme.2020.720p", InfoHash: h("b"), Seeds: 5, Quality: Quality720p, SizeBytes: 800 << 20},
		{Title: "Filme.2020.1080p.WEB", InfoHash: h("c"), Seeds: 2, Quality: Quality1080p, SizeBytes: 5 << 20},
	}}
	res := NewAggregator(Config{}, p).Search(context.Background(), Query{TMDBID: 1})
	if len(res.Sources) != 3 {
		t.Fatalf("esperava 3 fontes (bloqueadas continuam visíveis): %+v", res.Sources)
	}
	order := []Risk{res.Sources[0].Risk, res.Sources[1].Risk, res.Sources[2].Risk}
	if !reflect.DeepEqual(order, []Risk{RiskOK, RiskSuspect, RiskBlocked}) {
		t.Errorf("ordem de risco errada: %v", order)
	}
}
