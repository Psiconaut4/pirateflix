package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// URL assinada (plan.md, seções 3.1 e 12.1): a api entrega ao cliente /stream/<ih>?file=N&exp=..&sig=..
// e /subs/<ih>?file=N[&track=S]&exp=..&sig=.., porque o <video> da TV não envia header de autorização.
//
//	sig = hex(HMAC-SHA256(STREAM_SECRET, caminho + "|" + file + "|" + exp))
//
// `caminho` é o caminho exato da requisição ("/stream/<ih>" ou "/subs/<ih>"), `file` é o valor do
// parâmetro file como veio na URL e `exp` é o instante de expiração em segundos Unix. Os parâmetros
// track e offset_ms NÃO entram na assinatura (o cliente ajusta a sincronia sem pedir outra URL).
//
// Sem STREAM_SECRET o streamer não exige assinatura (modo de desenvolvimento).

var errSignature = errors.New("assinatura inválida ou expirada")

// signMedia calcula a assinatura em hexadecimal. Função pura (testável).
func signMedia(secret []byte, path, file, exp string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(path + "|" + file + "|" + exp))
	return hex.EncodeToString(m.Sum(nil))
}

// verifyMedia confere assinatura (em tempo constante) e validade. O erro é sempre o mesmo, para não
// revelar se falhou a assinatura ou o prazo.
func verifyMedia(secret []byte, path, file, expStr, sigHex string, now time.Time) error {
	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil {
		return errSignature
	}
	got, err := hex.DecodeString(sigHex)
	if err != nil {
		return errSignature
	}
	want, _ := hex.DecodeString(signMedia(secret, path, file, expStr))
	okSig := hmac.Equal(got, want) // tempo constante
	if !okSig || now.Unix() > exp {
		return errSignature
	}
	return nil
}

// authorizeMedia protege /stream e /subs. Devolve false (já respondendo 403) se a URL não for válida.
func (s *server) authorizeMedia(w http.ResponseWriter, r *http.Request) bool {
	if len(s.cfg.streamSecret) == 0 {
		return true // modo dev: sem assinatura
	}
	// O ffprobe/ffmpeg internos leem /stream por 127.0.0.1 com o token aleatório do processo
	// (verify.go); eles não têm URL assinada. Só /stream aceita essa exceção.
	if h := r.Header.Get(verifyHeader); h != "" && strings.HasPrefix(r.URL.Path, "/stream/") &&
		subtle.ConstantTimeCompare([]byte(h), []byte(s.verifyToken)) == 1 {
		return true
	}
	q := r.URL.Query()
	if err := verifyMedia(s.cfg.streamSecret, r.URL.Path, q.Get("file"), q.Get("exp"), q.Get("sig"), time.Now()); err != nil {
		http.Error(w, "acesso negado: link inválido ou expirado", http.StatusForbidden)
		return false
	}
	return true
}
