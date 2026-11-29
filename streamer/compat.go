package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// Modo compat: GET /stream/{ih}?file=N&compat=1&audio=K[&start=SEC]
//
// Para arquivos cujo áudio o navegador/celular não decodifica (AC3, E-AC3, DTS...: o vídeo toca e o
// som some), o ffmpeg lê o arquivo pela própria porta do streamer e devolve um MP4 fragmentado com
//
//	vídeo COPIADO (custo de CPU baixo) + a faixa de áudio K convertida para AAC estéreo.
//
// O fluxo é sequencial, sem Range e sem duração: buscar um ponto é pedir de novo com &start=SEC
// (o player faz isso). O ffmpeg cai no keyframe anterior a SEC, então a imagem pode começar alguns
// segundos antes do pedido. Limitações: HEVC e iOS/Safari (que exige Range) não são cobertos aqui.

const compatMaxStart = 24 * 3600

// ffmpegCompatArgs monta a linha de comando. Função pura (testável). start <= 0 = do início.
func ffmpegCompatArgs(url, token string, start float64, audioIdx int) []string {
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error"}
	if start > 0 {
		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}
	args = append(args,
		"-headers", verifyHeader+": "+token+"\r\n", "-i", url,
		"-map", "0:v:0", "-map", "0:"+strconv.Itoa(audioIdx),
		"-c:v", "copy",
		"-c:a", "aac", "-ac", "2", "-b:a", "160k",
		"-sn", "-dn",
		"-max_muxing_queue_size", "2048",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof",
		"-f", "mp4", "pipe:1",
	)
	return args
}

// audioStreamOK confere se idx é mesmo uma faixa de áudio do arquivo (o valor vem do cliente).
func audioStreamOK(rep fileReport, idx int) bool {
	for _, st := range rep.Streams {
		if st.Index == idx && st.Type == "audio" {
			return true
		}
	}
	return false
}

// serveCompat atende o modo compat. Já passou pela autorização e pela verificação do arquivo.
func (s *server) serveCompat(w http.ResponseWriter, r *http.Request, sess *session, idx int) {
	q := r.URL.Query()
	rep, err := s.verifyFile(r.Context(), sess, idx)
	if err != nil || !rep.OK {
		http.Error(w, "arquivo indisponível", http.StatusServiceUnavailable)
		return
	}
	audioIdx, err := strconv.Atoi(q.Get("audio"))
	if err != nil || !audioStreamOK(*rep, audioIdx) {
		http.Error(w, "parâmetro audio inválido", http.StatusBadRequest)
		return
	}
	var start float64
	if v := q.Get("start"); v != "" {
		start, err = strconv.ParseFloat(v, 64)
		if err != nil || start < 0 || start > compatMaxStart {
			http.Error(w, "parâmetro start inválido", http.StatusBadRequest)
			return
		}
	}
	_, port, err := net.SplitHostPort(s.cfg.addr)
	if err != nil {
		http.Error(w, "ADDR inválido", http.StatusInternalServerError)
		return
	}

	select { // limita conversões simultâneas
	case s.compatSem <- struct{}{}:
		defer func() { <-s.compatSem }()
	default:
		w.Header().Set("Retry-After", "5")
		http.Error(w, "servidor ocupado convertendo outros vídeos; tente de novo em instantes", http.StatusServiceUnavailable)
		return
	}

	// Cancela se o cliente sair (busca/fechou) ou se a sessão for removida.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		select {
		case <-sess.ctx.Done():
			cancel()
		case <-ctx.Done():
		}
	}()

	url := fmt.Sprintf("http://127.0.0.1:%s/stream/%s?file=%d", port, sess.ih, idx)
	cmd := exec.CommandContext(ctx, s.cfg.ffmpeg, ffmpegCompatArgs(url, s.verifyToken, start, audioIdx)...)
	var errb limitedBuf
	cmd.Stderr = &errb
	out, err := cmd.StdoutPipe()
	if err != nil {
		http.Error(w, "falha ao iniciar a conversão", http.StatusInternalServerError)
		return
	}
	if err := cmd.Start(); err != nil {
		msg := "falha ao iniciar a conversão"
		var nf *exec.Error
		if errors.As(err, &nf) {
			msg = "ffmpeg indisponível (defina FFMPEG_PATH)"
		}
		s.log.Warn("compat: ffmpeg não iniciou", "err", err)
		http.Error(w, msg, http.StatusServiceUnavailable)
		return
	}

	began := time.Now()
	h := w.Header()
	h.Set("Content-Type", "video/mp4")
	h.Set("Cache-Control", "no-store")
	sess.active.Add(1)
	defer sess.active.Add(-1)
	sess.touch()
	defer sess.touch()

	buf := make([]byte, 64<<10)
	var sent int64
	rc := http.NewResponseController(w)
	for {
		n, rerr := out.Read(buf)
		if n > 0 {
			if sent == 0 {
				w.WriteHeader(http.StatusOK)
			}
			if _, werr := w.Write(buf[:n]); werr != nil {
				break // cliente saiu
			}
			sent += int64(n)
			_ = rc.Flush()
		}
		if rerr != nil {
			break
		}
	}
	cancel()
	werr := cmd.Wait()
	if sent == 0 {
		s.log.Warn("compat: ffmpeg não gerou saída", "ih", sess.ih, "file", idx, "err", werr, "stderr", firstLine(errb.String()))
		http.Error(w, "não foi possível converter o áudio deste arquivo", http.StatusBadGateway)
		return
	}
	s.log.Info("stream compat", "ih", sess.ih, "file", idx, "audio", audioIdx, "start", start,
		"bytes", sent, "dur_ms", time.Since(began).Milliseconds())
}

// limitedBuf guarda só o começo da saída de erro do ffmpeg.
type limitedBuf struct{ b bytes.Buffer }

func (l *limitedBuf) Write(p []byte) (int, error) {
	if room := 4096 - l.b.Len(); room > 0 {
		l.b.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
func (l *limitedBuf) String() string { return strings.TrimSpace(l.b.String()) }

var _ io.Writer = (*limitedBuf)(nil)
