// Package streamurl assina e confere as URLs de mídia (plan.md, seção 12.1). O streamer valida
// com o mesmo algoritmo (streamer/auth.go), então qualquer mudança aqui exige mudar lá.
//
//	sig = hex(HMAC-SHA256(secret, caminho + "|" + file + "|" + exp))
//
// onde caminho é "/stream/<ih>" ou "/subs/<ih>", file é o índice do arquivo e exp é o instante de
// expiração em segundos Unix. track e offset_ms ficam FORA da assinatura.
package streamurl

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"
)

var ErrInvalid = errors.New("assinatura inválida ou expirada")

// Sign devolve a assinatura em hexadecimal.
func Sign(secret []byte, path, file string, exp int64) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(path + "|" + file + "|" + strconv.FormatInt(exp, 10)))
	return hex.EncodeToString(m.Sum(nil))
}

// Verify confere a assinatura em tempo constante e a validade.
func Verify(secret []byte, path, file string, exp int64, sigHex string, now time.Time) error {
	got, err := hex.DecodeString(sigHex)
	if err != nil {
		return ErrInvalid
	}
	want, _ := hex.DecodeString(Sign(secret, path, file, exp))
	if !hmac.Equal(got, want) || now.Unix() > exp {
		return ErrInvalid
	}
	return nil
}

// Stream monta /stream/<ih>?file=N&exp=..&sig=.. (relativa à origem; o cliente a usa como está).
func Stream(secret []byte, infoHash string, file int, expires time.Time) string {
	path := "/stream/" + infoHash
	f := strconv.Itoa(file)
	exp := expires.Unix()
	return path + "?file=" + f + "&exp=" + strconv.FormatInt(exp, 10) + "&sig=" + Sign(secret, path, f, exp)
}

// Subs monta /subs/<ih>?file=N[&track=S]&exp=..&sig=.. . track < 0 significa "legenda em arquivo"
// (sem o parâmetro track). O cliente acrescenta &offset_ms=±N por conta própria.
func Subs(secret []byte, infoHash string, file, track int, expires time.Time) string {
	path := "/subs/" + infoHash
	f := strconv.Itoa(file)
	exp := expires.Unix()
	u := path + "?file=" + f
	if track >= 0 {
		u += "&track=" + strconv.Itoa(track)
	}
	return u + "&exp=" + strconv.FormatInt(exp, 10) + "&sig=" + Sign(secret, path, f, exp)
}
