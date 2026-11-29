package sources

import (
	"regexp"
	"strings"
)

// Análise do NOME da release (sem baixar nada): idioma de áudio provável e sinais de risco.
// Tudo aqui é heurística. O idioma e o conteúdo reais só são conhecidos ao abrir o torrent
// (streamer: /api/verify), e a segurança nunca é garantida (ver plan.md, seção 10.7).

// ---- idioma ---------------------------------------------------------------------------------

// Marcas de outros idiomas: se aparecerem, NÃO se infere inglês (o idioma fica desconhecido).
var otherLangTokens = map[string]bool{
	"french": true, "vff": true, "vfq": true, "vfi": true, "vostfr": true, "truefrench": true,
	"german": true, "deutsch": true, "ger": true, "italian": true, "ita": true,
	"spanish": true, "spa": true, "latino": true, "castellano": true,
	"russian": true, "rus": true, "japanese": true, "jpn": true, "korean": true, "kor": true,
	"hindi": true, "tamil": true, "telugu": true, "chinese": true, "mandarin": true,
	"cantonese": true, "thai": true, "turkish": true, "polish": true, "dutch": true,
	"swedish": true, "nordic": true, "arabic": true, "hebrew": true, "multi": true,
}

// parseLanguages devolve os idiomas de áudio prováveis e se foram INFERIDOS.
//   - explícito (inferred=false): o nome diz (dublado, pt-br, eng, english).
//   - inferido (inferred=true): "dual" (convenção brasileira: pt-br + original) ou nenhuma marca de
//     idioma (releases em inglês costumam omitir; um filme estrangeiro sem marca seria classificado
//     errado como "en", por isso a UI mostra o asterisco).
//   - desconhecido (nil, false): há marca de outro idioma.
func parseLanguages(name string) (langs []string, inferred bool) {
	n := norm(name)
	toks := strings.Fields(n)
	set := make(map[string]bool, len(toks))
	for _, t := range toks {
		set[t] = true
	}
	pt := set["dublado"] || set["dublada"] || set["ptbr"] || set["brazilian"] || set["nacional"] ||
		strings.Contains(n, " pt br ")
	en := set["eng"] || set["english"]
	if pt || en {
		if pt {
			langs = append(langs, "pt-br")
		}
		if en {
			langs = append(langs, "en")
		}
		return langs, false
	}
	if set["dual"] {
		return []string{"pt-br", "en"}, true
	}
	for _, t := range toks {
		if otherLangTokens[t] {
			return nil, false
		}
	}
	return []string{"en"}, true
}

// FilterAudio mantém só as fontes cujo áudio (explícito ou inferido) inclui lang. Vazio = tudo.
func FilterAudio(list []Source, lang string) []Source {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if lang == "" {
		return list
	}
	out := make([]Source, 0, len(list))
	for _, s := range list {
		for _, l := range s.AudioLangs {
			if l == lang {
				out = append(out, s)
				break
			}
		}
	}
	return out
}

// ---- risco ----------------------------------------------------------------------------------

type Risk string

const (
	RiskOK      Risk = "ok"
	RiskSuspect Risk = "suspect" // exige confirmação do usuário
	RiskBlocked Risk = "blocked" // não pode ser reproduzido
)

var riskRank = map[Risk]int{RiskOK: 0, RiskSuspect: 1, RiskBlocked: 2}

// minVideoBytes é um palpite inicial: abaixo disso um "filme" ou episódio é suspeito.
const minVideoBytes = 30 << 20

var (
	reBlockedExt = regexp.MustCompile(`(?i)\.(exe|msi|bat|cmd|scr|lnk|vbs|vbe|jse|ps1|jar|apk|dll|hta|reg|dmg|pif|cpl)\s*$`)
	reSuspectExt = regexp.MustCompile(`(?i)\.(rar|zip|7z|iso|img|tar|gz|r\d\d)\s*$`)
)

var (
	blockedWords = map[string]bool{"keygen": true, "activator": true, "cracked": true}
	suspectWords = map[string]bool{"installer": true, "setup": true, "downloader": true, "password": true, "codecpack": true}
)

// assessRelease avalia nome e tamanho. Não substitui a verificação do conteúdo real no streamer.
func assessRelease(name string, size int64) (Risk, []string) {
	level := RiskOK
	var reasons []string
	raise := func(l Risk, why string) {
		if riskRank[l] > riskRank[level] {
			level = l
		}
		reasons = append(reasons, why)
	}

	if reBlockedExt.MatchString(name) {
		raise(RiskBlocked, "o nome termina em extensão de executável/script, não de vídeo")
	}
	if reSuspectExt.MatchString(name) {
		raise(RiskSuspect, "o nome termina em extensão de arquivo compactado/imagem, não de vídeo")
	}
	for _, t := range strings.Fields(norm(name)) {
		switch {
		case blockedWords[t]:
			raise(RiskBlocked, "o nome contém \""+t+"\" (típico de software, não de filme)")
		case suspectWords[t]:
			raise(RiskSuspect, "o nome contém \""+t+"\" (típico de instalador/golpe)")
		}
	}
	if strings.Contains(norm(name), " codec pack ") {
		raise(RiskSuspect, "o nome menciona \"codec pack\" (golpe comum)")
	}
	if size > 0 && size < minVideoBytes {
		raise(RiskSuspect, "tamanho muito pequeno para um filme ou episódio")
	}
	return level, reasons
}
