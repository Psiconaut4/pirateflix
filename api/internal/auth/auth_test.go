package auth

import (
	"strings"
	"testing"
	"time"
)

func TestLimiterEsperaCrescente(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := NewLimiter(3, time.Second, 10*time.Second, time.Hour)
	l.now = func() time.Time { return now }

	if l.Check("ana") != 0 {
		t.Fatal("chave nova deveria estar liberada")
	}
	// três falhas grátis
	for i := 0; i < 3; i++ {
		l.Fail("ana")
		if w := l.Check("ana"); w != 0 {
			t.Fatalf("falha %d não deveria esperar, esperou %v", i+1, w)
		}
	}
	// 4ª falha: 1 s; 5ª: 2 s; 6ª: 4 s; 7ª: 8 s; 8ª: teto de 10 s
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second, 10 * time.Second}
	for i, w := range want {
		l.Fail("ana")
		if got := l.Check("ana"); got != w {
			t.Fatalf("falha %d: espera %v, esperado %v", i+4, got, w)
		}
	}
	// o tempo passa: libera
	now = now.Add(11 * time.Second)
	if l.Check("ana") != 0 {
		t.Error("depois da espera deveria liberar")
	}
	// outra chave não é afetada
	if l.Check("bia") != 0 {
		t.Error("chaves independentes")
	}
}

func TestLimiterSucessoEResetPorTempo(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	l := NewLimiter(1, time.Second, time.Minute, 30*time.Minute)
	l.now = func() time.Time { return now }

	l.Fail("x")
	l.Fail("x") // acima do limite: bloqueia
	if l.Check("x") == 0 {
		t.Fatal("deveria estar bloqueado")
	}
	l.Success("x")
	if l.Check("x") != 0 {
		t.Error("login correto deveria zerar")
	}

	// falhas antigas são esquecidas: depois de reset sem falhas, volta a ter tentativas grátis
	l.Fail("y")
	l.Fail("y")
	now = now.Add(31 * time.Minute)
	l.Fail("y")
	if l.Check("y") != 0 {
		t.Error("falhas antigas deveriam ter sido esquecidas")
	}
}

func TestSenhaArgon2id(t *testing.T) {
	h, err := HashPassword("uma senha qualquer")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$") {
		t.Errorf("formato inesperado: %.20s", h)
	}
	if !CheckPassword(h, "uma senha qualquer") {
		t.Error("senha correta recusada")
	}
	if CheckPassword(h, "outra") {
		t.Error("senha errada aceita")
	}
	if CheckPassword("lixo", "x") || CheckPassword("", "x") {
		t.Error("hash inválido não pode validar")
	}
}

func TestToken(t *testing.T) {
	tok, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if len(tok) != 43 { // 32 bytes em base64url sem padding
		t.Errorf("token com %d caracteres", len(tok))
	}
	if string(HashToken(tok)) != string(hash) || len(hash) != 32 {
		t.Error("hash do token inconsistente")
	}
	tok2, _, _ := NewToken()
	if tok == tok2 {
		t.Error("tokens repetidos")
	}
}
