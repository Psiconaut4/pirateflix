package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Verificação do ARQUIVO de vídeo antes de servi-lo, em duas etapas:
//
//	1) RÁPIDA e bloqueante (~1 s): assinatura real dos primeiros bytes. Um executável, ZIP, RAR,
//	   script ou página web renomeado para .mkv é barrado aqui, antes de qualquer byte ir ao cliente.
//	2) EM SEGUNDO PLANO: ffprobe confirma que há um stream de vídeo válido e lista as faixas reais
//	   (áudio, legendas embutidas). Pode levar >10 s num torrent frio (precisa do índice no fim do
//	   arquivo), por isso não bloqueia o início da reprodução. Se reprovar, o relatório vira
//	   ok=false e o /stream passa a recusar o arquivo (403) nas requisições seguintes.
//
// O resultado fica em cache por arquivo.
//
// Limites (ver plan.md, 10.7): isto não detecta um arquivo de mídia feito para explorar uma falha
// do decodificador, nem malware dentro de arquivos compactados (que o streamer nunca abre).

const verifyHeader = "X-P4-Verify" // o próprio ffprobe passa por /stream sem repetir a verificação

type streamInfo struct {
	Index    int    `json:"index"`
	Type     string `json:"type"` // video, audio, subtitle
	Codec    string `json:"codec"`
	Profile  string `json:"profile,omitempty"`
	Lang     string `json:"lang,omitempty"`  // como está na tag do arquivo (ISO 639-2: eng, por...)
	Title    string `json:"title,omitempty"` // tag "title" (ex.: "Brazilian"); texto de terceiros, só exibir como texto
	Channels int    `json:"channels,omitempty"`
	// Convertible: legenda em TEXTO, que dá para extrair como WebVTT (PGS/DVD, em imagem, não).
	Convertible bool `json:"convertible,omitempty"`
}

type fileReport struct {
	OK           bool         `json:"ok"`
	ProbePending bool         `json:"probe_pending"` // etapa 2 (ffprobe) ainda em andamento
	Reasons      []string     `json:"reasons,omitempty"`
	Container    string       `json:"container,omitempty"`
	Duration     float64      `json:"duration_sec,omitempty"`
	Streams      []streamInfo `json:"streams,omitempty"`
	Hints        []string     `json:"hints,omitempty"` // compatibilidade com navegador/TV
	TookMs       int64        `json:"took_ms"`

	sig string // contêiner reconhecido pela assinatura ("" = não reconhecida)
}

// reportEntry guarda o relatório de um arquivo. ready fecha quando a etapa 1 termina; a etapa 2
// atualiza rep depois, sob mu.
type reportEntry struct {
	mu    sync.Mutex
	rep   fileReport
	ready chan struct{}
	err   error // falha transitória da etapa 1 (escrito antes de fechar ready)
}

func (e *reportEntry) snapshot() fileReport {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.rep
}

func (e *reportEntry) set(r fileReport) {
	e.mu.Lock()
	e.rep = r
	e.mu.Unlock()
}

// sniffContainer olha só os primeiros bytes. kind != "" = contêiner de vídeo conhecido;
// bad != "" = assinatura de algo que NÃO é vídeo (executável, compactado, página web...).
func sniffContainer(b []byte) (kind, bad string) {
	has := func(p string) bool { return bytes.HasPrefix(b, []byte(p)) }
	lower := strings.ToLower(string(b[:min(len(b), 64)]))
	switch {
	case has("MZ"):
		return "", "executável do Windows (PE) disfarçado de vídeo"
	case has("\x7fELF"):
		return "", "executável Linux (ELF) disfarçado de vídeo"
	case has("#!"):
		return "", "script disfarçado de vídeo"
	case has("PK\x03\x04"):
		return "", "arquivo ZIP/APK/JAR disfarçado de vídeo"
	case has("Rar!"):
		return "", "arquivo RAR disfarçado de vídeo"
	case has("7z\xbc\xaf\x27\x1c"):
		return "", "arquivo 7z disfarçado de vídeo"
	case has("%PDF"):
		return "", "PDF disfarçado de vídeo"
	case strings.HasPrefix(lower, "<!doctype") || strings.HasPrefix(lower, "<html") || strings.HasPrefix(lower, "<?xml"):
		return "", "página web/XML disfarçada de vídeo"
	case has("\x1a\x45\xdf\xa3"):
		return "matroska/webm", ""
	case len(b) >= 12 && containsAny(string(b[4:8]), "ftyp", "moov", "mdat", "free", "wide", "skip", "pnot"):
		return "mp4/mov", ""
	case len(b) >= 12 && has("RIFF") && string(b[8:12]) == "AVI ":
		return "avi", ""
	case has("FLV"):
		return "flv", ""
	case has("\x30\x26\xb2\x75\x8e\x66\xcf\x11"):
		return "asf/wmv", ""
	case has("OggS"):
		return "ogg", ""
	case has("\x00\x00\x01\xba") || has("\x00\x00\x01\xb3"):
		return "mpeg", ""
	case len(b) > 188 && b[0] == 0x47 && b[188] == 0x47, len(b) > 196 && b[4] == 0x47 && b[196] == 0x47:
		return "mpegts", ""
	}
	return "", ""
}

func containsAny(s string, opts ...string) bool {
	for _, o := range opts {
		if s == o {
			return true
		}
	}
	return false
}

type ffprobeOut struct {
	Streams []struct {
		Index       int               `json:"index"`
		CodecType   string            `json:"codec_type"`
		CodecName   string            `json:"codec_name"`
		Profile     string            `json:"profile"`
		Channels    int               `json:"channels"`
		Tags        map[string]string `json:"tags"`
		Disposition map[string]int    `json:"disposition"`
	} `json:"streams"`
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
	} `json:"format"`
}

// Codecs que costumam não tocar em <video> de navegador/TV sem remux/transcodificação.
var weakAudio = map[string]bool{"ac3": true, "eac3": true, "dts": true, "truehd": true, "mlp": true, "dca": true}
var weakVideo = map[string]string{
	"hevc":       "H.265/HEVC: só alguns navegadores e TVs reproduzem",
	"mpeg4":      "MPEG-4 ASP (XviD/DivX): navegadores em geral não reproduzem",
	"msmpeg4v3":  "DivX 3: navegadores não reproduzem",
	"vc1":        "VC-1: navegadores não reproduzem",
	"mpeg2video": "MPEG-2: navegadores não reproduzem",
	"wmv3":       "WMV: navegadores não reproduzem",
}

// parseProbe transforma a saída JSON do ffprobe em relatório. Função pura (testável).
func parseProbe(b []byte) (fileReport, error) {
	var o ffprobeOut
	if err := json.Unmarshal(b, &o); err != nil {
		return fileReport{}, fmt.Errorf("saída do ffprobe inválida: %w", err)
	}
	rep := fileReport{Container: o.Format.FormatName}
	rep.Duration, _ = strconv.ParseFloat(o.Format.Duration, 64)

	hasVideo := false
	for _, s := range o.Streams {
		if s.CodecType != "video" && s.CodecType != "audio" && s.CodecType != "subtitle" {
			continue
		}
		si := streamInfo{Index: s.Index, Type: s.CodecType, Codec: s.CodecName, Profile: s.Profile, Channels: s.Channels}
		for k, v := range s.Tags {
			switch {
			case strings.EqualFold(k, "language") && v != "und":
				si.Lang = strings.ToLower(v)
			case strings.EqualFold(k, "title"):
				if r := []rune(v); len(r) > 60 {
					v = string(r[:60]) + "…"
				}
				si.Title = v
			}
		}
		si.Convertible = s.CodecType == "subtitle" && textSubCodecs[s.CodecName]
		rep.Streams = append(rep.Streams, si)
		if s.CodecType == "video" && s.Disposition["attached_pic"] != 1 {
			hasVideo = true
			if h, ok := weakVideo[s.CodecName]; ok {
				rep.Hints = append(rep.Hints, h)
			}
		}
		if s.CodecType == "audio" && weakAudio[s.CodecName] {
			lang := si.Lang
			if lang == "" {
				lang = "?"
			}
			rep.Hints = append(rep.Hints, fmt.Sprintf("áudio %s (%s): costuma não tocar no navegador/TV (precisa de remux/transcodificação, ainda não implementada)", s.CodecName, lang))
		}
	}
	if !hasVideo {
		rep.Reasons = append(rep.Reasons, "nenhum stream de vídeo encontrado no arquivo")
	}
	if strings.Contains(rep.Container, "matroska") {
		rep.Hints = append(rep.Hints, "container Matroska (MKV): a reprodução direta depende do navegador/TV")
	}
	rep.OK = hasVideo
	return rep, nil
}

// verifyFile devolve o relatório do arquivo (do cache, ou rodando a verificação uma única vez).
func (s *server) verifyFile(ctx context.Context, sess *session, idx int) (*fileReport, error) {
	sess.vmu.Lock()
	e, exists := sess.reports[idx]
	if !exists {
		e = &reportEntry{ready: make(chan struct{})}
		sess.reports[idx] = e
		go s.verifyAsync(sess, idx, e)
	}
	sess.vmu.Unlock()

	// Espera só a etapa 1 (rápida); a etapa 2 (ffprobe) atualiza o relatório depois.
	select {
	case <-e.ready:
		if e.err != nil {
			return nil, e.err
		}
		r := e.snapshot()
		return &r, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// verifyAsync roda as duas etapas com contexto próprio: o cliente desistir não deve deixar o
// cache em estado ruim.
func (s *server) verifyAsync(sess *session, idx int, e *reportEntry) {
	ctx, cancel := context.WithTimeout(sess.ctx, 90*time.Second) // sess.ctx: drop da sessão cancela
	defer cancel()
	sess.active.Add(1)
	defer sess.active.Add(-1)
	sess.touch()
	start := time.Now()

	rep, err := s.sniffFile(ctx, sess, idx)
	if err != nil { // falha transitória (sem peers, timeout): não cachear, a próxima chamada tenta de novo
		e.err = err
		sess.vmu.Lock()
		delete(sess.reports, idx)
		sess.vmu.Unlock()
		close(e.ready)
		return
	}
	rep.TookMs = time.Since(start).Milliseconds()
	e.set(rep)
	close(e.ready)
	if !rep.OK {
		return
	}

	final := s.probeFile(ctx, sess, idx, rep)
	final.TookMs = time.Since(start).Milliseconds()
	e.set(final)
	s.log.Info("verificação concluída", "ih", sess.ih, "file", idx, "ok", final.OK,
		"container", final.Container, "total_ms", final.TookMs)
}

// sniffFile = etapa 1: lê os primeiros bytes e confere a assinatura. ok => ProbePending.
func (s *server) sniffFile(ctx context.Context, sess *session, idx int) (fileReport, error) {
	f := sess.t.Files()[idx]
	reader := f.NewReader()
	reader.SetContext(ctx)
	reader.SetResponsive()
	head := make([]byte, 512)
	n, err := io.ReadFull(reader, head)
	_ = reader.Close()
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return fileReport{}, fmt.Errorf("lendo o início do arquivo: %w", err)
	}
	kind, bad := sniffContainer(head[:n])
	if bad != "" {
		return fileReport{OK: false, Reasons: []string{"o conteúdo real do arquivo é " + bad}}, nil
	}
	return fileReport{OK: true, ProbePending: true, sig: kind}, nil
}

// probeFile = etapa 2: ffprobe pela própria porta do streamer (o cabeçalho especial dispensa a
// verificação, senão ela esperaria por si mesma). Só reprova quando o arquivo é DEFINITIVAMENTE
// inválido; falha técnica (ffprobe ausente, timeout, erro de rede) mantém ok com um aviso, para
// uma pane de infraestrutura não parecer "arquivo malicioso".
func (s *server) probeFile(ctx context.Context, sess *session, idx int, prev fileReport) fileReport {
	soft := func(why string) fileReport {
		s.log.Warn("ffprobe não concluiu", "ih", sess.ih, "file", idx, "motivo", why)
		r := prev
		r.ProbePending = false
		r.Hints = append(append([]string(nil), prev.Hints...), "não foi possível analisar as faixas do arquivo ("+why+"); só a assinatura foi verificada")
		return r
	}
	_, port, err := net.SplitHostPort(s.cfg.addr)
	if err != nil {
		return soft("ADDR inválido")
	}
	url := fmt.Sprintf("http://127.0.0.1:%s/stream/%s?file=%d", port, sess.ih, idx)
	cmd := exec.CommandContext(ctx, s.cfg.ffprobe, "-v", "error", "-print_format", "json",
		"-show_format", "-show_streams", "-probesize", "5000000", "-analyzeduration", "5000000",
		"-headers", verifyHeader+": "+s.verifyToken+"\r\n", "-i", url)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		var nf *exec.Error
		switch {
		case errors.As(err, &nf):
			return soft("ffprobe indisponível; defina FFPROBE_PATH")
		case ctx.Err() != nil:
			return soft("tempo esgotado")
		case strings.Contains(errb.String(), "Invalid data found"):
			// o ffprobe leu o arquivo e ele não é um contêiner de mídia válido
			return fileReport{OK: false, Container: prev.Container,
				Reasons: []string{"o ffprobe não reconheceu o arquivo como vídeo: " + firstLine(errb.String())}}
		}
		return soft("erro do ffprobe: " + firstLine(errb.String()))
	}
	rep, err := parseProbe(out.Bytes())
	if err != nil {
		return soft("saída inválida do ffprobe")
	}
	if prev.sig == "" && rep.OK {
		rep.Hints = append(rep.Hints, "assinatura de arquivo incomum, mas o ffprobe encontrou vídeo válido")
	}
	return rep
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 200 {
		s = s[:200] + "…"
	}
	return s
}

// GET /api/verify/{ih}?file=N  -> relatório do arquivo (ok=false quando reprovado).
func (s *server) handleVerify(w http.ResponseWriter, r *http.Request) {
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
	if _, ok := videoMime(files[idx].DisplayPath()); !ok {
		http.Error(w, "o arquivo não é vídeo", http.StatusBadRequest)
		return
	}
	rep, err := s.verifyFile(r.Context(), sess, idx)
	if err != nil {
		http.Error(w, "falha na verificação: "+err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, rep)
}
