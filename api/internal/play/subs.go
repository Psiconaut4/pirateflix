package play

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Regra de legenda automática, portada de api/cmd/devserver/web/sublogic.js (plan.md, seção 10.8),
// agora generalizada pela preferência de idioma da legenda do perfil. A decisão usa o áudio REAL
// do arquivo (ffprobe), não o nome da release.

var langAlias = map[string]string{
	"por": "pt", "pob": "pt", "ptbr": "pt", "eng": "en", "spa": "es", "ger": "de", "deu": "de",
	"fre": "fr", "fra": "fr", "ita": "it", "dut": "nl", "nld": "nl", "rus": "ru", "jpn": "ja",
	"kor": "ko", "chi": "zh", "zho": "zh", "swe": "sv", "dan": "da", "fin": "fi", "nor": "no",
	"nob": "no", "pol": "pl",
}

var langLabels = map[string]string{
	"pt": "Português", "en": "Inglês", "es": "Espanhol", "de": "Alemão", "fr": "Francês", "it": "Italiano",
	"nl": "Holandês", "ru": "Russo", "ja": "Japonês", "ko": "Coreano", "zh": "Chinês", "sv": "Sueco",
	"da": "Dinamarquês", "fi": "Finlandês", "no": "Norueguês", "pl": "Polonês",
}

// CanonLang normaliza códigos de arquivo e de nome: "por", "pt", "pt-BR", "PT_br" -> "pt";
// "eng" -> "en"; código desconhecido -> ele mesmo; vazio -> "".
func CanonLang(code string) string {
	c := strings.ToLower(strings.TrimSpace(code))
	if c == "" {
		return ""
	}
	if a, ok := langAlias[c]; ok {
		return a
	}
	base := c
	if i := strings.IndexAny(c, "-_"); i >= 0 {
		base = c[:i]
	}
	if a, ok := langAlias[base]; ok {
		return a
	}
	return base
}

// LangLabel é o nome do idioma em português para a interface.
func LangLabel(code string) string {
	c := CanonLang(code)
	if c == "" {
		return "Idioma não informado"
	}
	if l, ok := langLabels[c]; ok {
		return l
	}
	return strings.ToUpper(c)
}

var (
	reForced    = regexp.MustCompile(`(?i)forced|for[çc]ad`)
	reBrazilian = regexp.MustCompile(`(?i)bra[sz]il|pt-?br|pob`)
)

// SubFile é uma legenda em arquivo dentro do torrent (informada pelo streamer).
type SubFile struct {
	Index int
	Path  string
	Lang  string // como no nome do arquivo (pt, pt-br, eng...)
}

// SubEmbedded é uma legenda de texto embutida no vídeo (faixa lida pelo ffprobe).
type SubEmbedded struct {
	Index int // índice do stream no arquivo
	Lang  string
	Title string
}

// SubExternal é uma legenda achada num provedor externo (OpenSubtitles); FileID identifica o arquivo lá.
type SubExternal struct {
	FileID    int
	Lang      string
	Brazilian bool
}

// SubOption é uma legenda candidata, já com o rótulo em português.
type SubOption struct {
	ID        string // "f<índice do arquivo>" ou "e<índice do stream>"
	Kind      string // "file", "external" (OpenSubtitles) ou "embedded"
	Index     int
	Lang      string // canônico: pt, en...
	Forced    bool
	Brazilian bool
	Label     string
}

func langRank(l string) int {
	switch l {
	case "pt":
		return 0
	case "en":
		return 1
	}
	return 2
}

// BuildSubOptions junta as legendas. Ordem: arquivos do torrent, externas (online) e embutidas.
// Arquivos e externas são instantâneas; as embutidas exigem extração (baixam o arquivo todo).
// Dentro de cada grupo, pt, en e depois os demais por idioma.
func BuildSubOptions(files []SubFile, emb []SubEmbedded, ext ...SubExternal) []SubOption {
	mk := func(kind string, idx int, rawLang, title string) SubOption {
		prefix := "f"
		switch kind {
		case "embedded":
			prefix = "e"
		case "external":
			prefix = "x"
		}
		return SubOption{
			ID: fmt.Sprintf("%s%d", prefix, idx), Kind: kind, Index: idx, Lang: CanonLang(rawLang),
			Forced:    reForced.MatchString(title),
			Brazilian: reBrazilian.MatchString(title) || reBrazilian.MatchString(rawLang),
		}
	}
	var fil, onl, emd []SubOption
	for _, f := range files {
		fil = append(fil, mk("file", f.Index, f.Lang, f.Path))
	}
	for _, e := range ext {
		o := mk("external", e.FileID, e.Lang, "")
		o.Brazilian = e.Brazilian
		onl = append(onl, o)
	}
	for _, e := range emb {
		emd = append(emd, mk("embedded", e.Index, e.Lang, e.Title))
	}
	sortGroup := func(l []SubOption) {
		sort.SliceStable(l, func(i, j int) bool {
			a, b := l[i], l[j]
			if ra, rb := langRank(a.Lang), langRank(b.Lang); ra != rb {
				return ra < rb
			}
			if a.Lang != b.Lang {
				return a.Lang < b.Lang
			}
			return a.Index < b.Index
		})
	}
	sortGroup(fil)
	sortGroup(onl)
	sortGroup(emd)
	out := append(append(fil, onl...), emd...)

	// Rótulos: "Português", "Português (Brasil)", "... (forçada)"; repetidos ganham número.
	count := map[string]int{}
	for i := range out {
		label := LangLabel(out[i].Lang)
		if out[i].Lang == "pt" && out[i].Brazilian {
			label += " (Brasil)"
		}
		if out[i].Forced {
			label += " (forçada)"
		}
		if out[i].Kind == "external" {
			label += " (online)"
		}
		count[label]++
		if n := count[label]; n > 1 {
			label = fmt.Sprintf("%s %d", label, n)
		}
		out[i].Label = label
	}
	return out
}

// pickBest: entre faixas do mesmo idioma, tira as "forçadas" (só traduzem trechos estrangeiros)
// e, para o português, prefere a marcada como brasileira. Preserva a ordem (arquivo antes de embutida).
func pickBest(list []SubOption, lang string) *SubOption {
	if len(list) == 0 {
		return nil
	}
	var full []SubOption
	for _, o := range list {
		if !o.Forced {
			full = append(full, o)
		}
	}
	pool := full
	if len(pool) == 0 {
		pool = list
	}
	if lang == "pt" {
		for i := range pool {
			if pool[i].Brazilian {
				return &pool[i]
			}
		}
	}
	return &pool[0]
}

// AutoPickSubtitle decide a legenda padrão a partir do áudio real do arquivo e do idioma
// preferido de legenda (preferred: "pt" ou "en"):
//  1. áudio já no idioma preferido -> sem legenda;
//  2. senão, o idioma preferido;
//  3. senão, o outro idioma (pt <-> en), se o áudio não for esse idioma;
//  4. senão, nenhuma.
//
// Com preferred = "pt" é exatamente a regra do sublogic.js. O motivo explica sempre a decisão.
func AutoPickSubtitle(audioLangs []string, opts []SubOption, preferred string) (*SubOption, string) {
	preferred = CanonLang(preferred)
	if preferred != "en" {
		preferred = "pt"
	}
	other := "en"
	if preferred == "en" {
		other = "pt"
	}
	aud := map[string]bool{}
	for _, a := range audioLangs {
		if c := CanonLang(a); c != "" {
			aud[c] = true
		}
	}
	of := func(lang string) []SubOption {
		var l []SubOption
		for _, o := range opts {
			if o.Lang == lang {
				l = append(l, o)
			}
		}
		return l
	}
	if aud[preferred] {
		return nil, "o áudio já está no idioma preferido"
	}
	if o := pickBest(of(preferred), preferred); o != nil {
		if len(aud) > 0 {
			return o, "áudio em outro idioma -> legenda no idioma preferido"
		}
		return o, "idioma do áudio desconhecido -> legenda no idioma preferido"
	}
	if !aud[other] {
		if o := pickBest(of(other), other); o != nil {
			return o, "sem legenda no idioma preferido -> usando o outro idioma"
		}
	}
	if len(opts) == 0 {
		return nil, "o arquivo não tem legendas"
	}
	return nil, "sem legenda adequada"
}
