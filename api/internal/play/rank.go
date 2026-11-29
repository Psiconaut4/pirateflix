// Package play escolhe a fonte, conversa com o streamer e monta a resposta de "reproduzir"
// (plan.md, seções 11.3 e 12.2). Este arquivo: ranking por preferências do perfil e rótulos das
// versões. Tudo aqui é lógica pura (testada em rank_test.go).
package play

import (
	"regexp"
	"sort"

	"p4stream/api/internal/sources"
)

// reCam: gravações de cinema (câmera, telesync...), de imagem e som ruins; nunca são a melhor escolha.
var reCam = regexp.MustCompile(`(?i)(^|[^a-z0-9])(cam|camrip|hdcam|hdts|telesync|telecine|hdtc|dvdscr|screener|pre-?dvd)([^a-z0-9]|$)`)

func isCam(s sources.Source) bool { return reCam.MatchString(s.Title) }

// Cortes de disponibilidade por seeds: PROPOSTA do plano (seção 12.2), a validar com uso real.
const (
	seedsGood   = 10 // >= 10: boa
	seedsMedium = 3  // 3 a 9: média; 1 a 2: baixa
)

// Availability traduz seeds em 3 níveis, sem expor a contagem ao cliente.
func Availability(seeds int) string {
	switch {
	case seeds >= seedsGood:
		return "good"
	case seeds >= seedsMedium:
		return "medium"
	default:
		return "low"
	}
}

// RankPrefs são as preferências do perfil que afetam a ordem das fontes.
type RankPrefs struct {
	Audio   string // "pt-br" ou "en"
	Quality string // "auto", "light" ou "best"
}

func riskOrder(r sources.Risk) int {
	switch r {
	case sources.RiskOK:
		return 0
	case sources.RiskSuspect:
		return 1
	default:
		return 2
	}
}

func hasLang(s sources.Source, lang string) bool {
	for _, l := range s.AudioLangs {
		if l == lang {
			return true
		}
	}
	return false
}

// audioTier: 0 = tem o áudio preferido; 1 = tem o "outro" idioma conhecido (pt-br/en); 2 = o resto.
func audioTier(s sources.Source, pref string) int {
	if hasLang(s, pref) {
		return 0
	}
	if hasLang(s, "en") || hasLang(s, "pt-br") {
		return 1
	}
	return 2
}

// qualityOrder: menor = melhor posição, conforme a preferência de qualidade do perfil.
//   - auto:  1080p primeiro (equilíbrio entre imagem e banda; 4K/HEVC costuma não tocar em TV),
//     depois 720p, 2160p, 480p.
//   - best:  maior resolução primeiro.
//   - light: a mais leve que ainda é HD primeiro (720p, depois 480p, 1080p, 2160p).
//
// Qualidade desconhecida vem sempre por último.
func qualityOrder(q sources.Quality, mode string) int {
	orders := map[string][]sources.Quality{
		"best":  {sources.Quality2160p, sources.Quality1080p, sources.Quality720p, sources.Quality480p},
		"light": {sources.Quality720p, sources.Quality480p, sources.Quality1080p, sources.Quality2160p},
		"auto":  {sources.Quality1080p, sources.Quality720p, sources.Quality2160p, sources.Quality480p},
	}
	list, ok := orders[mode]
	if !ok {
		list = orders["auto"]
	}
	for i, x := range list {
		if x == q {
			return i
		}
	}
	return len(list)
}

// lessSource define a ordem das fontes para um perfil:
//  1. risco (ok, suspeita, bloqueada);
//  2. gravação de cinema (cam/telesync) por último; idioma de áudio preferido;
//  3. disponibilidade mínima (fontes com poucos seeds vão para trás: início lento);
//  4. qualidade conforme a preferência;
//  5. seeds; 6. tamanho (menor primeiro, exceto em "best": maior primeiro; tamanho desconhecido por último);
//  7. infohash, só para a ordem ser determinística.
func lessSource(a, b sources.Source, p RankPrefs) bool {
	if ra, rb := riskOrder(a.Risk), riskOrder(b.Risk); ra != rb {
		return ra < rb
	}
	if ca, cb := isCam(a), isCam(b); ca != cb {
		return !ca // gravação de cinema vai para trás, mesmo com o áudio preferido
	}
	if ta, tb := audioTier(a, p.Audio), audioTier(b, p.Audio); ta != tb {
		return ta < tb
	}
	if la, lb := a.Seeds < seedsMedium, b.Seeds < seedsMedium; la != lb {
		return !la
	}
	if qa, qb := qualityOrder(a.Quality, p.Quality), qualityOrder(b.Quality, p.Quality); qa != qb {
		return qa < qb
	}
	if a.Seeds != b.Seeds {
		return a.Seeds > b.Seeds
	}
	if a.SizeBytes != b.SizeBytes {
		if a.SizeBytes == 0 || b.SizeBytes == 0 {
			return a.SizeBytes != 0 // tamanho desconhecido por último
		}
		if p.Quality == "best" {
			return a.SizeBytes > b.SizeBytes
		}
		return a.SizeBytes < b.SizeBytes
	}
	return a.InfoHash < b.InfoHash
}

// RankSources ordena a lista no lugar (estável).
func RankSources(list []sources.Source, p RankPrefs) {
	sort.SliceStable(list, func(i, j int) bool { return lessSource(list[i], list[j], p) })
}

// AudioKind resume o idioma da fonte para o contrato: "pt-br", "en", "multi" (mais de um idioma)
// ou "unknown".
func AudioKind(s sources.Source) string {
	seen := map[string]bool{}
	for _, l := range s.AudioLangs {
		if l != "" {
			seen[l] = true
		}
	}
	switch {
	case len(seen) > 1:
		return "multi"
	case seen["pt-br"]:
		return "pt-br"
	case seen["en"]:
		return "en"
	default:
		return "unknown"
	}
}
