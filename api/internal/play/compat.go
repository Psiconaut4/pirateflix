package play

import (
	"strconv"
	"strings"
)

// Áudio que o <video> do navegador/celular decodifica sozinho. Qualquer outro (AC3, E-AC3, DTS,
// TrueHD, PCM...) toca sem som: nesses casos o streamer converte só o áudio para AAC (modo compat).
var browserAudio = map[string]bool{"aac": true, "mp3": true, "opus": true, "vorbis": true, "flac": true}

// pickAudio escolhe a faixa de áudio a tocar e diz se o arquivo precisa do modo compat.
//
// A faixa é a do idioma preferido (pt-br -> "pt", en -> "en"); sem ela, a primeira. O navegador só
// toca a faixa padrão (a primeira do arquivo) e não troca de faixa; por isso o modo compat também
// vale quando a escolhida não é a primeira, mesmo que o codec seja compatível.
// Devolve (índice da faixa no arquivo, idioma canônico dela, compat). Sem faixa de áudio: compat=false.
func pickAudio(rep *Report, prefAudio string) (idx int, lang string, compat bool) {
	want := "pt"
	if prefAudio == "en" {
		want = "en"
	}
	var first, chosen *StreamEntry
	for i := range rep.Streams {
		st := &rep.Streams[i]
		if st.Type != "audio" {
			continue
		}
		if first == nil {
			first = st
		}
		if chosen == nil && CanonLang(st.Lang) == want {
			chosen = st
		}
	}
	if first == nil {
		return 0, "", false
	}
	if chosen == nil {
		chosen = first
	}
	playable := browserAudio[strings.ToLower(chosen.Codec)]
	return chosen.Index, CanonLang(chosen.Lang), !playable || chosen != first
}

// compatQuery acrescenta à URL assinada os parâmetros do modo compat (ficam fora da assinatura).
func compatQuery(streamURL string, audioIdx int) string {
	return streamURL + "&compat=1&audio=" + strconv.Itoa(audioIdx)
}
