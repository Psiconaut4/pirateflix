package streamurl

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

var secret = []byte("segredo-de-teste-0123456789")

const ih = "0123456789abcdef0123456789abcdef01234567"

func TestSignVerify(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	exp := now.Add(10 * time.Minute).Unix()
	sig := Sign(secret, "/stream/"+ih, "2", exp)

	if err := Verify(secret, "/stream/"+ih, "2", exp, sig, now); err != nil {
		t.Fatalf("assinatura válida recusada: %v", err)
	}
	if err := Verify(secret, "/stream/"+ih, "2", exp, sig, now.Add(11*time.Minute)); err == nil {
		t.Error("URL expirada deveria ser recusada")
	}
	if err := Verify(secret, "/stream/"+ih, "3", exp, sig, now); err == nil {
		t.Error("outro arquivo com a mesma assinatura deveria ser recusado")
	}
	if err := Verify(secret, "/subs/"+ih, "2", exp, sig, now); err == nil {
		t.Error("outro caminho com a mesma assinatura deveria ser recusado")
	}
	if err := Verify([]byte("outro-segredo-0123456789"), "/stream/"+ih, "2", exp, sig, now); err == nil {
		t.Error("segredo diferente deveria ser recusado")
	}
	if err := Verify(secret, "/stream/"+ih, "2", exp, "nao-e-hex", now); err == nil {
		t.Error("assinatura que não é hexadecimal deveria ser recusada")
	}
	if err := Verify(secret, "/stream/"+ih, "2", exp, "", now); err == nil {
		t.Error("assinatura vazia deveria ser recusada")
	}
}

func TestURLsBatemComAssinatura(t *testing.T) {
	exp := time.Unix(1_800_000_600, 0)
	now := time.Unix(1_800_000_000, 0)

	check := func(raw, wantPath string) {
		t.Helper()
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if u.Path != wantPath {
			t.Fatalf("caminho %q, esperado %q", u.Path, wantPath)
		}
		q := u.Query()
		e, _ := strconv.ParseInt(q.Get("exp"), 10, 64)
		if err := Verify(secret, u.Path, q.Get("file"), e, q.Get("sig"), now); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	check(Stream(secret, ih, 4, exp), "/stream/"+ih)
	check(Subs(secret, ih, 5, -1, exp), "/subs/"+ih)
	emb := Subs(secret, ih, 0, 7, exp)
	check(emb, "/subs/"+ih)
	if !strings.Contains(emb, "&track=7&") {
		t.Errorf("faltou o track na URL: %s", emb)
	}
}
