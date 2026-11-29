package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anacrolix/torrent"
)

// Legendas EMBUTIDAS no vídeo (MKV/MP4), plan.md seção 10.2, item 2.
//
// Custo: as legendas ficam intercaladas com o vídeo no arquivo, então o ffmpeg precisa ler o
// arquivo INTEIRO (baixá-lo do torrent). Por isso a extração só começa quando alguém pede
// (POST /api/subs/{ih}?file=N), roda em segundo plano numa única passada que gera TODAS as faixas
// de texto, e o progresso pode ser consultado (GET /api/subs/{ih}?file=N). Depois de pronta, cada
// faixa sai em GET /subs/{ih}?file=N&track=S como WebVTT (com offset_ms opcional).
// Legendas em imagem (PGS, DVD) não são convertíveis para WebVTT e ficam de fora.

const maxSubTracks = 32

// Codecs de legenda em TEXTO que o ffmpeg converte para WebVTT.
var textSubCodecs = map[string]bool{
	"subrip": true, "srt": true, "ass": true, "ssa": true, "mov_text": true,
	"webvtt": true, "text": true, "subviewer": true, "microdvd": true,
}

type subJob struct {
	mu      sync.Mutex
	state   string // running | done | error
	err     string
	dir     string
	tracks  []int
	ready   map[int]bool
	started time.Time
	file    *torrent.File
}

type subTrackStatus struct {
	Index int  `json:"index"`
	Ready bool `json:"ready"`
}

type subJobStatus struct {
	State       string           `json:"state"` // none | running | done | error
	Error       string           `json:"error,omitempty"`
	ProgressPct int              `json:"progress_pct"`
	ElapsedSec  int              `json:"elapsed_sec"`
	Tracks      []subTrackStatus `json:"tracks,omitempty"`
}

func (j *subJob) status() subJobStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	st := subJobStatus{State: j.state, Error: j.err, ElapsedSec: int(time.Since(j.started).Seconds())}
	for _, t := range j.tracks {
		st.Tracks = append(st.Tracks, subTrackStatus{Index: t, Ready: j.ready[t]})
	}
	switch {
	case j.state == "done":
		st.ProgressPct = 100
	case j.file != nil && j.file.Length() > 0:
		// Aproximação: fração do arquivo já baixada (inclui o que a reprodução baixou).
		st.ProgressPct = int(100 * j.file.BytesCompleted() / j.file.Length())
		if st.ProgressPct > 99 {
			st.ProgressPct = 99
		}
	}
	return st
}

// convertibleSubTracks devolve os índices (de stream) das legendas de texto do relatório.
func convertibleSubTracks(rep fileReport) []int {
	var out []int
	for _, st := range rep.Streams {
		if st.Type == "subtitle" && st.Convertible {
			out = append(out, st.Index)
			if len(out) == maxSubTracks {
				break
			}
		}
	}
	return out
}

// ffmpegSubArgs monta a linha de comando: uma leitura do arquivo (via /stream, com o cabeçalho que
// dispensa a verificação) e uma saída WebVTT por faixa. Só inteiros entram nos nomes dos arquivos.
func ffmpegSubArgs(url, token, dir string, tracks []int) []string {
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-headers", verifyHeader + ": " + token + "\r\n", "-i", url}
	for _, t := range tracks {
		args = append(args, "-map", fmt.Sprintf("0:%d", t), "-c:s", "webvtt", "-f", "webvtt",
			filepath.Join(dir, fmt.Sprintf("%d.vtt", t)))
	}
	return args
}

// fileFromRequest valida sessão, metadados, índice e que o arquivo é vídeo.
func (s *server) fileFromRequest(w http.ResponseWriter, r *http.Request) (*session, int, *torrent.File, bool) {
	sess := s.getSession(strings.ToLower(r.PathValue("ih")))
	if sess == nil {
		http.NotFound(w, r)
		return nil, 0, nil, false
	}
	select {
	case <-sess.t.GotInfo():
	default:
		http.Error(w, "metadados ainda não disponíveis", http.StatusServiceUnavailable)
		return nil, 0, nil, false
	}
	files := sess.t.Files()
	idx, err := strconv.Atoi(r.URL.Query().Get("file"))
	if err != nil || idx < 0 || idx >= len(files) {
		http.Error(w, "parâmetro file inválido", http.StatusBadRequest)
		return nil, 0, nil, false
	}
	if _, ok := videoMime(files[idx].DisplayPath()); !ok {
		http.Error(w, "o arquivo não é vídeo", http.StatusBadRequest)
		return nil, 0, nil, false
	}
	return sess, idx, files[idx], true
}

// POST /api/subs/{ih}?file=N  -> inicia (ou retoma o status de) a extração das legendas embutidas.
func (s *server) handleSubsStart(w http.ResponseWriter, r *http.Request) {
	sess, idx, f, ok := s.fileFromRequest(w, r)
	if !ok {
		return
	}
	sess.vmu.Lock()
	e := sess.reports[idx]
	sess.vmu.Unlock()
	if e == nil {
		http.Error(w, "verifique o arquivo antes (GET /api/verify)", http.StatusConflict)
		return
	}
	select {
	case <-e.ready:
	default:
		http.Error(w, "verificação do arquivo em andamento", http.StatusConflict)
		return
	}
	rep := e.snapshot()
	if !rep.OK {
		http.Error(w, "arquivo reprovado na verificação", http.StatusForbidden)
		return
	}
	if rep.ProbePending {
		http.Error(w, "análise das faixas em andamento; tente de novo em instantes", http.StatusConflict)
		return
	}
	tracks := convertibleSubTracks(rep)
	if len(tracks) == 0 {
		http.Error(w, "o arquivo não tem legenda embutida em texto", http.StatusNotFound)
		return
	}

	sess.jmu.Lock()
	j := sess.jobs[idx]
	if j != nil {
		j.mu.Lock()
		failed := j.state == "error"
		j.mu.Unlock()
		if !failed {
			sess.jmu.Unlock()
			writeJSON(w, j.status())
			return
		}
	}
	select {
	case s.subSem <- struct{}{}:
	default:
		sess.jmu.Unlock()
		http.Error(w, "já há extrações demais em andamento; tente depois", http.StatusTooManyRequests)
		return
	}
	j = &subJob{state: "running", tracks: tracks, ready: map[int]bool{}, started: time.Now(), file: f,
		dir: filepath.Join(s.cfg.dataDir, sess.ih, "_p4subs", strconv.Itoa(idx))}
	sess.jobs[idx] = j
	sess.jmu.Unlock()

	go s.runSubJob(sess, idx, j)
	writeJSON(w, j.status())
}

func (s *server) runSubJob(sess *session, idx int, j *subJob) {
	defer func() { <-s.subSem }()
	sess.active.Add(1) // o janitor não remove o torrent no meio da extração
	defer sess.active.Add(-1)
	ctx, cancel := context.WithTimeout(sess.ctx, s.cfg.subsTimeout)
	defer cancel()

	finish := func(ready map[int]bool, errMsg string) {
		j.mu.Lock()
		defer j.mu.Unlock()
		j.ready = ready
		switch {
		case len(ready) == 0:
			j.state = "error"
			if errMsg == "" {
				errMsg = "nenhuma faixa foi extraída"
			}
			j.err = errMsg
		default:
			j.state = "done"
			j.err = errMsg // erro parcial, se houve
		}
	}

	if err := os.MkdirAll(j.dir, 0o755); err != nil {
		finish(nil, "criando diretório: "+err.Error())
		return
	}
	_, port, err := net.SplitHostPort(s.cfg.addr)
	if err != nil {
		finish(nil, "ADDR inválido")
		return
	}
	url := fmt.Sprintf("http://127.0.0.1:%s/stream/%s?file=%d", port, sess.ih, idx)
	cmd := exec.CommandContext(ctx, s.cfg.ffmpeg, ffmpegSubArgs(url, s.verifyToken, j.dir, j.tracks)...)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	runErr := cmd.Run()

	errMsg := ""
	if runErr != nil {
		var nf *exec.Error
		switch {
		case errors.As(runErr, &nf):
			errMsg = "ffmpeg indisponível (defina FFMPEG_PATH)"
		case ctx.Err() != nil:
			errMsg = "extração cancelada ou excedeu o tempo"
		default:
			errMsg = firstLine(errb.String())
		}
		s.log.Warn("extração de legendas embutidas", "ih", sess.ih, "file", idx, "err", errMsg)
	}
	// Mesmo com erro, aproveita as faixas que saíram completas.
	ready := map[int]bool{}
	for _, t := range j.tracks {
		p := filepath.Join(j.dir, fmt.Sprintf("%d.vtt", t))
		if st, err := os.Stat(p); err == nil && st.Size() > 0 && st.Size() <= 8<<20 {
			if b, err := os.ReadFile(p); err == nil && bytes.HasPrefix(b, []byte("WEBVTT")) {
				ready[t] = true
			}
		}
	}
	finish(ready, errMsg)
	s.log.Info("legendas embutidas extraídas", "ih", sess.ih, "file", idx, "faixas", len(ready),
		"segundos", int(time.Since(j.started).Seconds()))
}

// GET /api/subs/{ih}?file=N  -> estado da extração (state=none se nunca foi pedida).
func (s *server) handleSubsStatus(w http.ResponseWriter, r *http.Request) {
	sess, idx, _, ok := s.fileFromRequest(w, r)
	if !ok {
		return
	}
	sess.jmu.Lock()
	j := sess.jobs[idx]
	sess.jmu.Unlock()
	if j == nil {
		writeJSON(w, subJobStatus{State: "none"})
		return
	}
	writeJSON(w, j.status())
}

// serveEmbeddedSub entrega uma faixa já extraída (GET /subs/{ih}?file=N&track=S).
func (s *server) serveEmbeddedSub(w http.ResponseWriter, r *http.Request, sess *session, idx int, trackStr string, offsetMs int64) {
	tr, err := strconv.Atoi(trackStr)
	if err != nil || tr < 0 {
		http.Error(w, "parâmetro track inválido", http.StatusBadRequest)
		return
	}
	sess.jmu.Lock()
	j := sess.jobs[idx]
	sess.jmu.Unlock()
	if j == nil {
		http.Error(w, "legenda ainda não extraída (POST /api/subs/{ih}?file=N)", http.StatusConflict)
		return
	}
	j.mu.Lock()
	ready, dir := j.ready[tr], j.dir
	j.mu.Unlock()
	if !ready { // também barra qualquer índice que não tenha sido extraído (nada de caminho livre)
		http.Error(w, "faixa ainda não disponível", http.StatusConflict)
		return
	}
	b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("%d.vtt", tr)))
	if err != nil {
		http.Error(w, "faixa indisponível", http.StatusGone)
		return
	}
	sess.touch()
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(shiftVTT(b, offsetMs))
}
