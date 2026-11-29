package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/anacrolix/torrent"
)

// Legendas dentro do torrent (plan.md, seção 10.2, item 1): detecta, descobre o idioma pelo
// nome do arquivo e entrega sempre em WebVTT, convertendo com ffmpeg quando preciso.

const maxSubBytes = 2 << 20 // legendas de texto são pequenas; acima disso algo está errado

// Limite do ajuste de sincronia (atraso/adiantamento da legenda): ±10 minutos.
const maxOffsetMs = 10 * 60 * 1000

var subFormats = map[string]string{".srt": "srt", ".vtt": "webvtt", ".ass": "ass", ".ssa": "ass"}

// Ex.: Sintel.pt.srt, Filme.2020.pt-BR.srt, Filme.eng.srt
var subLang = regexp.MustCompile(`(?i)\.([a-z]{2,3}(?:[-_][a-z0-9]{2,4})?)\.(?:srt|vtt|ass|ssa)$`)

type subInfo struct {
	Index  int    `json:"index"`
	Path   string `json:"path"`
	Lang   string `json:"lang"` // "" quando o nome do arquivo não informa o idioma
	Format string `json:"format"`
	Size   int64  `json:"size"`
}

func subtitleFiles(files []*torrent.File) []subInfo {
	var out []subInfo
	for i, f := range files {
		name := f.DisplayPath()
		format, ok := subFormats[strings.ToLower(filepath.Ext(name))]
		if !ok {
			continue
		}
		lang := ""
		if m := subLang.FindStringSubmatch(name); m != nil {
			lang = strings.ReplaceAll(strings.ToLower(m[1]), "_", "-")
		}
		out = append(out, subInfo{Index: i, Path: name, Lang: lang, Format: format, Size: f.Length()})
	}
	return out
}

// GET /subs/{ih}?file=N  -> a legenda do arquivo N do torrent, em WebVTT.
func (s *server) handleSubs(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeMedia(w, r) { // URL assinada (auth.go)
		return
	}
	ih := strings.ToLower(r.PathValue("ih"))
	sess := s.getSession(ih)
	if sess == nil {
		http.NotFound(w, r)
		return
	}
	select {
	case <-sess.t.GotInfo():
	default:
		http.Error(w, "metadados ainda não disponíveis", http.StatusServiceUnavailable)
		return
	}
	files := sess.t.Files()
	idx, err := strconv.Atoi(r.URL.Query().Get("file"))
	if err != nil || idx < 0 || idx >= len(files) {
		http.Error(w, "parâmetro file inválido", http.StatusBadRequest)
		return
	}
	f := files[idx]
	// offset_ms > 0 atrasa a legenda (aparece mais tarde); < 0 adianta.
	var offsetMs int64
	if v := r.URL.Query().Get("offset_ms"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < -maxOffsetMs || n > maxOffsetMs {
			http.Error(w, "offset_ms inválido (inteiro entre -600000 e 600000)", http.StatusBadRequest)
			return
		}
		offsetMs = n
	}
	// track=S: legenda EMBUTIDA no vídeo `file`, já extraída (ver subs_embedded.go).
	if tr := r.URL.Query().Get("track"); tr != "" {
		s.serveEmbeddedSub(w, r, sess, idx, tr, offsetMs)
		return
	}
	format, ok := subFormats[strings.ToLower(filepath.Ext(f.DisplayPath()))]
	if !ok {
		http.Error(w, "o arquivo não é uma legenda", http.StatusBadRequest)
		return
	}
	if f.Length() > maxSubBytes {
		http.Error(w, "legenda grande demais", http.StatusRequestEntityTooLarge)
		return
	}

	sess.active.Add(1)
	defer sess.active.Add(-1)
	sess.touch()
	defer sess.touch()

	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	reader := f.NewReader()
	defer reader.Close()
	reader.SetContext(ctx)
	raw, err := io.ReadAll(io.LimitReader(reader, maxSubBytes))
	if err != nil {
		http.Error(w, "falha lendo a legenda do torrent: "+err.Error(), http.StatusBadGateway)
		return
	}

	vtt := raw
	if format != "webvtt" {
		vtt, err = s.toWebVTT(ctx, raw, format)
		if err != nil {
			s.log.Warn("convertendo legenda", "ih", ih, "file", idx, "err", err)
			http.Error(w, "falha convertendo a legenda", http.StatusBadGateway)
			return
		}
	} else if !bytes.HasPrefix(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), []byte("WEBVTT")) {
		http.Error(w, "WebVTT inválido", http.StatusUnprocessableEntity)
		return
	}

	vtt = shiftVTT(vtt, offsetMs)

	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=3600") // a URL muda com offset_ms
	_, _ = w.Write(vtt)
}

var cueTime = regexp.MustCompile(`(?:(\d{2,}):)?(\d{2}):(\d{2})\.(\d{3})`)

// shiftVTT soma offsetMs a todos os cues. Tempo inicial negativo vira 0; cue que termina em
// ou antes de 0 é removido (não há como exibi-lo). Cabeçalho, NOTE e STYLE ficam intactos, e as
// configurações do cue (position, align...) são preservadas. Sai sempre em HH:MM:SS.mmm.
func shiftVTT(vtt []byte, offsetMs int64) []byte {
	if offsetMs == 0 {
		return vtt
	}
	blocks := strings.Split(strings.ReplaceAll(string(vtt), "\r\n", "\n"), "\n\n")
	out := make([]string, 0, len(blocks))
	for _, b := range blocks {
		lines := strings.Split(b, "\n")
		keep := true
		for i, ln := range lines {
			if !strings.Contains(ln, "-->") {
				continue
			}
			loc := cueTime.FindAllStringSubmatchIndex(ln, 2)
			if len(loc) < 2 {
				break // linha de tempo fora do padrão: deixa como está
			}
			start, end := cueMs(ln, loc[0])+offsetMs, cueMs(ln, loc[1])+offsetMs
			if end <= 0 {
				keep = false
				break
			}
			if start < 0 {
				start = 0
			}
			lines[i] = ln[:loc[0][0]] + fmtCueMs(start) + ln[loc[0][1]:loc[1][0]] + fmtCueMs(end) + ln[loc[1][1]:]
			break
		}
		if keep {
			out = append(out, strings.Join(lines, "\n"))
		}
	}
	return []byte(strings.Join(out, "\n\n"))
}

// cueMs lê um timestamp já localizado pelo regexp (grupos: horas opcionais, min, seg, ms).
func cueMs(ln string, loc []int) int64 {
	g := func(n int) int64 {
		if loc[2*n] < 0 {
			return 0
		}
		v, _ := strconv.ParseInt(ln[loc[2*n]:loc[2*n+1]], 10, 64)
		return v
	}
	return ((g(1)*60+g(2))*60+g(3))*1000 + g(4)
}

func fmtCueMs(ms int64) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// Windows-1252, bytes 0x80..0x9F (o resto coincide com Latin-1). 0 = byte indefinido.
var cp1252High = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021,
	0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014,
	0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

// decodeCP1252 converte para UTF-8 e descarta (contando) os bytes indefinidos.
func decodeCP1252(b []byte) (out []byte, dropped int) {
	out = make([]byte, 0, len(b)+len(b)/8)
	for _, c := range b {
		if c >= 0x80 && c < 0xA0 {
			r := cp1252High[c-0x80]
			if r == 0 {
				dropped++
				continue
			}
			out = utf8.AppendRune(out, r)
			continue
		}
		out = utf8.AppendRune(out, rune(c))
	}
	return out, dropped
}

// toWebVTT converte via ffmpeg (stdin -> stdout). O conteúdo nunca vai para a linha de comando.
func (s *server) toWebVTT(ctx context.Context, in []byte, format string) ([]byte, error) {
	if !utf8.Valid(in) {
		// Legendas antigas costumam vir em Windows-1252 (acentos do português, espanhol, etc.).
		// Decodifica aqui, e não com -sub_charenc: o ffmpeg descarta o cue INTEIRO quando acha um
		// byte indefinido (visto em Sintel.it.srt, byte 0x9D em "più"). Limitação: se o arquivo
		// estiver em outra codificação (ex.: CP1251, ISO-8859-2), o texto sai errado.
		var dropped int
		in, dropped = decodeCP1252(in)
		if dropped > 0 {
			s.log.Warn("legenda com bytes inválidos para Windows-1252 descartados", "bytes", dropped)
		}
	}
	args := []string{"-hide_banner", "-loglevel", "error",
		"-f", format, "-i", "pipe:0", "-f", "webvtt", "pipe:1"}

	cmd := exec.CommandContext(ctx, s.cfg.ffmpeg, args...)
	cmd.Stdin = bytes.NewReader(in)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		var nf *exec.Error
		if errors.As(err, &nf) {
			return nil, errors.New("ffmpeg não encontrado (defina FFMPEG_PATH): " + err.Error())
		}
		return nil, errors.New(strings.TrimSpace(errb.String()) + ": " + err.Error())
	}
	if !bytes.HasPrefix(out.Bytes(), []byte("WEBVTT")) {
		return nil, errors.New("saída do ffmpeg não é WebVTT")
	}
	return out.Bytes(), nil
}
