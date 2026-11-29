package subtitles

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SRTToVTT converte SRT em WebVTT e desloca todos os tempos por offsetMs (positivo atrasa a legenda,
// como o offset_ms do streamer). Cues que terminam antes de 0 são descartados.
func SRTToVTT(raw []byte, offsetMs int) []byte {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	text := string(raw)
	if !utf8.ValidString(text) {
		text = latin1ToUTF8(raw)
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")

	var out strings.Builder
	out.WriteString("WEBVTT\n\n")
	for _, block := range strings.Split(text, "\n\n") {
		lines := strings.Split(strings.TrimSpace(block), "\n")
		ti := -1
		for i, l := range lines {
			if reTiming.MatchString(l) {
				ti = i
				break
			}
		}
		if ti < 0 || ti == len(lines)-1 {
			continue
		}
		m := reTiming.FindStringSubmatch(lines[ti])
		start, end := toMs(m[1], m[2], m[3], m[4])+offsetMs, toMs(m[5], m[6], m[7], m[8])+offsetMs
		if end <= 0 {
			continue
		}
		if start < 0 {
			start = 0
		}
		fmt.Fprintf(&out, "%s --> %s\n%s\n\n", fmtMs(start), fmtMs(end), strings.Join(lines[ti+1:], "\n"))
	}
	return []byte(out.String())
}

var reTiming = regexp.MustCompile(`(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})\s*-->\s*(\d{1,2}):(\d{2}):(\d{2})[,.](\d{1,3})`)

func toMs(h, m, s, ms string) int {
	hh, _ := strconv.Atoi(h)
	mm, _ := strconv.Atoi(m)
	ss, _ := strconv.Atoi(s)
	for len(ms) < 3 {
		ms += "0"
	}
	mi, _ := strconv.Atoi(ms)
	return ((hh*60+mm)*60+ss)*1000 + mi
}

func fmtMs(t int) string {
	return fmt.Sprintf("%02d:%02d:%02d.%03d", t/3600000, t/60000%60, t/1000%60, t%1000)
}

// latin1ToUTF8: legendas antigas em ISO-8859-1/CP1252 (comum em português). Bytes 0x80-0x9F
// (aspas e travessões do CP1252) são mapeados; os indefinidos viram espaço.
func latin1ToUTF8(b []byte) string {
	cp := map[byte]rune{0x80: '€', 0x91: '‘', 0x92: '’', 0x93: '“', 0x94: '”', 0x95: '•', 0x96: '–', 0x97: '—', 0x85: '…', 0x99: '™'}
	var sb strings.Builder
	for _, c := range b {
		switch {
		case c < 0x80, c >= 0xA0:
			sb.WriteRune(rune(c))
		default:
			if r, ok := cp[c]; ok {
				sb.WriteRune(r)
			} else {
				sb.WriteRune(' ')
			}
		}
	}
	return sb.String()
}
