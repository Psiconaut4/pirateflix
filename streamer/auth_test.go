package main

import (
	"testing"
	"time"
)

func TestVerifyMedia(t *testing.T) {
	secret := []byte("segredo-de-teste-0123456789")
	now := time.Unix(1_800_000_000, 0)
	exp := "1800000600"
	path := "/stream/0123456789abcdef0123456789abcdef01234567"
	sig := signMedia(secret, path, "3", exp)

	if err := verifyMedia(secret, path, "3", exp, sig, now); err != nil {
		t.Fatalf("assinatura válida recusada: %v", err)
	}
	cases := []struct {
		nome                    string
		secret                  []byte
		path, file, exp, sigHex string
		now                     time.Time
	}{
		{"expirada", secret, path, "3", exp, sig, now.Add(11 * time.Minute)},
		{"arquivo trocado", secret, path, "4", exp, sig, now},
		{"caminho trocado", secret, "/subs/0123456789abcdef0123456789abcdef01234567", "3", exp, sig, now},
		{"exp adulterado", secret, path, "3", "1900000000", sig, now},
		{"segredo errado", []byte("outro-segredo-0123456789"), path, "3", exp, sig, now},
		{"sig não hexadecimal", secret, path, "3", exp, "zz", now},
		{"sig vazia", secret, path, "3", exp, "", now},
		{"exp inválido", secret, path, "3", "abc", sig, now},
	}
	for _, c := range cases {
		if err := verifyMedia(c.secret, c.path, c.file, c.exp, c.sigHex, c.now); err == nil {
			t.Errorf("%s: deveria ser recusada", c.nome)
		}
	}
}
