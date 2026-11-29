package play

import "testing"

// Casos portados de api/cmd/devserver/web/sublogic.test.js.

func TestCanonLang(t *testing.T) {
	for _, c := range []string{"por", "pt", "pt-BR", "PT_br", "ptbr", "pob"} {
		if got := CanonLang(c); got != "pt" {
			t.Errorf("%q -> %q", c, got)
		}
	}
	for _, c := range []string{"eng", "en", "EN"} {
		if got := CanonLang(c); got != "en" {
			t.Errorf("%q -> %q", c, got)
		}
	}
	if CanonLang("ger") != "de" || CanonLang("fre") != "fr" || CanonLang("") != "" || CanonLang("xyz") != "xyz" {
		t.Error("aliases errados")
	}
	if LangLabel("por") != "Português" || LangLabel("") != "Idioma não informado" {
		t.Error("rótulos errados")
	}
}

func sintelEmb() []SubEmbedded {
	var out []SubEmbedded
	for i, l := range []string{"eng", "ger", "spa", "fre", "ita", "por", "dut", "swe", "dan", "fin", "nor"} {
		out = append(out, SubEmbedded{Index: i + 2, Lang: l})
	}
	return out
}

func TestAutoAudioIngles(t *testing.T) {
	o, why := AutoPickSubtitle([]string{"eng"}, BuildSubOptions(nil, sintelEmb()), "pt")
	if o == nil || o.Lang != "pt" || o.Kind != "embedded" || o.Index != 7 || o.ID != "e7" {
		t.Fatalf("esperava a faixa 'por' (stream 7): %+v (%s)", o, why)
	}
}

func TestAutoAudioJaPortugues(t *testing.T) {
	o, _ := AutoPickSubtitle([]string{"por", "eng"}, BuildSubOptions(nil, sintelEmb()), "pt")
	if o != nil {
		t.Errorf("áudio em português não deve ter legenda: %+v", o)
	}
}

func TestAutoSemPortuguesUsaInglesSoSeAudioNaoForIngles(t *testing.T) {
	opts := BuildSubOptions(nil, []SubEmbedded{{Index: 2, Lang: "eng"}, {Index: 3, Lang: "ger"}})
	if o, _ := AutoPickSubtitle([]string{"jpn"}, opts, "pt"); o == nil || o.Lang != "en" {
		t.Errorf("áudio japonês: esperava inglês, veio %+v", o)
	}
	if o, _ := AutoPickSubtitle([]string{"eng"}, opts, "pt"); o != nil {
		t.Errorf("áudio inglês + só legenda inglesa: não deve ligar (%+v)", o)
	}
}

func TestAutoAudioDesconhecido(t *testing.T) {
	o, why := AutoPickSubtitle(nil, BuildSubOptions(nil, []SubEmbedded{{Index: 5, Lang: "por"}}), "pt")
	if o == nil || o.Lang != "pt" || why == "" {
		t.Errorf("áudio desconhecido deveria tentar português: %+v", o)
	}
}

func TestAutoArquivoAntesDeEmbutida(t *testing.T) {
	ext := []SubFile{{Index: 9, Lang: "pt-br", Path: "Filme/Filme.pt-BR.srt"}}
	emb := []SubEmbedded{{Index: 2, Lang: "por"}}
	opts := BuildSubOptions(ext, emb)
	if opts[0].Kind != "file" {
		t.Fatal("arquivos devem vir primeiro")
	}
	o, _ := AutoPickSubtitle([]string{"eng"}, opts, "pt")
	if o == nil || o.Kind != "file" || o.Index != 9 {
		t.Errorf("arquivo deveria ganhar da embutida: %+v", o)
	}
}

func TestAutoEvitaForcadaEPrefereBrasileira(t *testing.T) {
	emb := []SubEmbedded{
		{Index: 2, Lang: "por", Title: "Forced"},
		{Index: 3, Lang: "por", Title: "European"},
		{Index: 4, Lang: "por", Title: "Brazilian"},
	}
	o, _ := AutoPickSubtitle([]string{"eng"}, BuildSubOptions(nil, emb), "pt")
	if o == nil || o.Index != 4 {
		t.Errorf("esperava a brasileira (4): %+v", o)
	}
	only := []SubEmbedded{{Index: 2, Lang: "por", Title: "forçada"}}
	if o, _ := AutoPickSubtitle([]string{"eng"}, BuildSubOptions(nil, only), "pt"); o == nil || o.Index != 2 {
		t.Errorf("se só há forçada, usa mesmo assim: %+v", o)
	}
}

func TestAutoSemLegendas(t *testing.T) {
	o, why := AutoPickSubtitle([]string{"eng"}, nil, "pt")
	if o != nil || why != "o arquivo não tem legendas" {
		t.Errorf("%+v %q", o, why)
	}
}

func TestOrdemEPreferenciaDeLegendaIngles(t *testing.T) {
	opts := BuildSubOptions(
		[]SubFile{{Index: 1, Lang: "es", Path: "a.es.srt"}, {Index: 2, Lang: "en", Path: "a.en.srt"}, {Index: 3, Lang: "pt", Path: "a.pt.srt"}},
		[]SubEmbedded{{Index: 5, Lang: "ger"}, {Index: 6, Lang: "por"}})
	var ids []string
	for _, o := range opts {
		ids = append(ids, o.ID)
	}
	want := []string{"f3", "f2", "f1", "e6", "e5"}
	if !equal(ids, want) {
		t.Errorf("ordem %v, esperado %v", ids, want)
	}
	// preferência de legenda em inglês: áudio japonês -> inglês primeiro
	if o, _ := AutoPickSubtitle([]string{"jpn"}, opts, "en"); o == nil || o.Lang != "en" {
		t.Errorf("preferência en: %+v", o)
	}
	// áudio inglês + preferência en: sem legenda
	if o, _ := AutoPickSubtitle([]string{"eng"}, opts, "en"); o != nil {
		t.Errorf("áudio já inglês: %+v", o)
	}
	// preferência en, sem legenda en, áudio japonês: cai no português
	semEn := BuildSubOptions([]SubFile{{Index: 3, Lang: "pt", Path: "a.pt.srt"}}, nil)
	if o, _ := AutoPickSubtitle([]string{"jpn"}, semEn, "en"); o == nil || o.Lang != "pt" {
		t.Errorf("fallback para pt: %+v", o)
	}
}

func TestRotulosDeLegenda(t *testing.T) {
	opts := BuildSubOptions(nil, []SubEmbedded{
		{Index: 2, Lang: "por", Title: "Brazilian"},
		{Index: 3, Lang: "por", Title: "Forced"},
		{Index: 4, Lang: "eng"},
		{Index: 5, Lang: "eng"},
	})
	got := map[string]string{}
	for _, o := range opts {
		got[o.ID] = o.Label
	}
	want := map[string]string{"e2": "Português (Brasil)", "e3": "Português (forçada)", "e4": "Inglês", "e5": "Inglês 2"}
	for id, l := range want {
		if got[id] != l {
			t.Errorf("%s: %q, esperado %q", id, got[id], l)
		}
	}
}

func TestExternalBeatsEmbeddedButNotFile(t *testing.T) {
	emb := []SubEmbedded{{Index: 4, Lang: "por"}}
	ext := []SubExternal{{FileID: 77, Lang: "pt", Brazilian: true}, {FileID: 78, Lang: "en"}}
	opts := BuildSubOptions(nil, emb, ext...)
	if opts[0].Kind != "external" || opts[len(opts)-1].Kind != "embedded" {
		t.Fatalf("ordem esperada: externas antes das embutidas: %+v", opts)
	}
	o, _ := AutoPickSubtitle([]string{"eng"}, opts, "pt")
	if o == nil || o.ID != "x77" || o.Label != "Português (Brasil) (online)" {
		t.Errorf("a online (instantânea) deve ser a automática: %+v", o)
	}
	files := []SubFile{{Index: 9, Lang: "pt-br", Path: "a.pt-br.srt"}} // pt-br: empata em "brasileira" e o arquivo vem primeiro
	o, _ = AutoPickSubtitle([]string{"eng"}, BuildSubOptions(files, emb, ext...), "pt")
	if o == nil || o.Kind != "file" {
		t.Errorf("arquivo do torrent vence a online: %+v", o)
	}
}
