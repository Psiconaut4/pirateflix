package play

import (
	"testing"

	"p4stream/api/internal/sources"
)

func TestAvailability(t *testing.T) {
	cases := map[int]string{0: "low", 1: "low", 2: "low", 3: "medium", 9: "medium", 10: "good", 500: "good"}
	for seeds, want := range cases {
		if got := Availability(seeds); got != want {
			t.Errorf("seeds=%d: %q, esperado %q", seeds, got, want)
		}
	}
}

func src(ih string, q sources.Quality, seeds int, size int64, langs ...string) sources.Source {
	return sources.Source{InfoHash: ih, Quality: q, Seeds: seeds, SizeBytes: size, AudioLangs: langs, Risk: sources.RiskOK}
}

func order(list []sources.Source) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = s.InfoHash
	}
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRankPorQualidade(t *testing.T) {
	mk := func() []sources.Source {
		return []sources.Source{
			src("a480", sources.Quality480p, 50, 700<<20, "pt-br"),
			src("b720", sources.Quality720p, 50, 1500<<20, "pt-br"),
			src("c1080", sources.Quality1080p, 50, 3000<<20, "pt-br"),
			src("d2160", sources.Quality2160p, 50, 12000<<20, "pt-br"),
			src("e???", sources.QualityUnknown, 50, 2000<<20, "pt-br"),
		}
	}
	cases := []struct {
		quality string
		want    []string
	}{
		{"auto", []string{"c1080", "b720", "d2160", "a480", "e???"}},
		{"best", []string{"d2160", "c1080", "b720", "a480", "e???"}},
		{"light", []string{"b720", "a480", "c1080", "d2160", "e???"}},
		{"", []string{"c1080", "b720", "d2160", "a480", "e???"}}, // desconhecido cai em auto
	}
	for _, c := range cases {
		list := mk()
		RankSources(list, RankPrefs{Audio: "pt-br", Quality: c.quality})
		if got := order(list); !equal(got, c.want) {
			t.Errorf("quality=%q: %v, esperado %v", c.quality, got, c.want)
		}
	}
}

func TestRankIdiomaRiscoEDisponibilidade(t *testing.T) {
	suspect := src("suspeita", sources.Quality1080p, 100, 3000<<20, "pt-br")
	suspect.Risk = sources.RiskSuspect
	list := []sources.Source{
		suspect,
		src("ingles", sources.Quality1080p, 200, 3000<<20, "en"),
		src("poucos", sources.Quality1080p, 2, 3000<<20, "pt-br"), // áudio certo, mas quase sem seeds
		src("dublado720", sources.Quality720p, 30, 1500<<20, "pt-br"),
		src("desconhecido", sources.Quality1080p, 300, 3000<<20),
	}
	RankSources(list, RankPrefs{Audio: "pt-br", Quality: "auto"})
	// ok com áudio preferido e boa disponibilidade; depois o de poucos seeds (ainda áudio preferido);
	// depois outro idioma; depois idioma desconhecido; a suspeita fica sempre por último.
	want := []string{"dublado720", "poucos", "ingles", "desconhecido", "suspeita"}
	if got := order(list); !equal(got, want) {
		t.Errorf("%v, esperado %v", got, want)
	}

	// preferência em inglês inverte o grupo de idioma
	list = []sources.Source{
		src("dub", sources.Quality1080p, 50, 3000<<20, "pt-br"),
		src("eng", sources.Quality1080p, 50, 3000<<20, "en"),
	}
	RankSources(list, RankPrefs{Audio: "en", Quality: "auto"})
	if got := order(list); !equal(got, []string{"eng", "dub"}) {
		t.Errorf("preferência en: %v", got)
	}
}

func TestRankDesempate(t *testing.T) {
	list := []sources.Source{
		src("pesado", sources.Quality1080p, 40, 5000<<20, "en"),
		src("leve", sources.Quality1080p, 40, 2000<<20, "en"),
		src("semtamanho", sources.Quality1080p, 40, 0, "en"),
		src("maisseeds", sources.Quality1080p, 90, 4000<<20, "en"),
	}
	RankSources(list, RankPrefs{Audio: "en", Quality: "auto"})
	if got := order(list); !equal(got, []string{"maisseeds", "leve", "pesado", "semtamanho"}) {
		t.Errorf("auto: %v", got)
	}
	RankSources(list, RankPrefs{Audio: "en", Quality: "best"})
	if got := order(list); !equal(got, []string{"maisseeds", "pesado", "leve", "semtamanho"}) {
		t.Errorf("best: %v", got)
	}
}

func TestAudioKind(t *testing.T) {
	cases := []struct {
		langs []string
		want  string
	}{
		{[]string{"pt-br"}, "pt-br"},
		{[]string{"en"}, "en"},
		{[]string{"pt-br", "en"}, "multi"},
		{nil, "unknown"},
		{[]string{"fr"}, "unknown"},
	}
	for _, c := range cases {
		if got := AudioKind(sources.Source{AudioLangs: c.langs}); got != c.want {
			t.Errorf("%v: %q, esperado %q", c.langs, got, c.want)
		}
	}
}

func TestCamReleasesGoLast(t *testing.T) {
	mk := func(title string, seeds int) sources.Source {
		return sources.Source{Title: title, Seeds: seeds, InfoHash: title, AudioLangs: []string{"pt-br"}, Quality: sources.Quality1080p}
	}
	list := []sources.Source{
		mk("Filme.2026.CAMRip.1080p", 500),
		mk("Filme.2026.1080p.WEB-DL", 20),
		mk("Filme 2026 HDTS x264", 300),
		mk("Filme.2026.720p.BluRay", 15),
	}
	RankSources(list, RankPrefs{Audio: "pt-br", Quality: "auto"})
	if isCam(list[0]) || isCam(list[1]) || !isCam(list[2]) || !isCam(list[3]) {
		t.Errorf("as gravações de cinema deveriam ficar no fim: %v", []string{list[0].Title, list[1].Title, list[2].Title, list[3].Title})
	}
	for _, ok := range []string{"The.Big.Bang.Theory.S01E01.1080p", "Camelot.2011.1080p", "Scam.1917.720p"} {
		if isCam(sources.Source{Title: ok}) {
			t.Errorf("falso positivo: %s", ok)
		}
	}
}
