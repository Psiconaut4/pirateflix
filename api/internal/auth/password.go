// Package auth reúne a parte sem banco da autenticação: hash de senha (argon2id), tokens de sessão
// e o limite de tentativas de login.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Parâmetros do argon2id: pontos de partida moderados (32 MiB, 2 passadas) para uma VPS pequena,
// onde o streamer também disputa memória. São gravados dentro do próprio hash, então podem
// ser aumentados depois sem invalidar as senhas já guardadas.
const (
	argonMemKiB  = 32 * 1024
	argonTime    = 2
	argonThreads = 2
	argonKeyLen  = 32
	argonSaltLen = 16
)

// hashSem limita quantos hashes rodam ao mesmo tempo (cada um usa 32 MiB).
var hashSem = make(chan struct{}, 4)

// HashPassword devolve "$argon2id$v=19$m=..,t=..,p=..$salt$hash" (base64 sem padding).
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	hashSem <- struct{}{}
	key := argon2.IDKey([]byte(password), salt, argonTime, argonMemKiB, argonThreads, argonKeyLen)
	<-hashSem
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemKiB, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// CheckPassword confere a senha contra o hash, em tempo constante na comparação final.
func CheckPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	// "", "argon2id", "v=19", "m=..,t=..,p=..", salt, hash
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var version int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &version); err != nil || version != argon2.Version {
		return false
	}
	var mem, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &t, &p); err != nil {
		return false
	}
	// Proteção contra um hash adulterado no banco pedindo memória absurda.
	if mem == 0 || mem > 256*1024 || t == 0 || t > 10 || p == 0 || p > 16 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) == 0 {
		return false
	}
	hashSem <- struct{}{}
	got := argon2.IDKey([]byte(password), salt, t, mem, p, uint32(len(want)))
	<-hashSem
	return subtle.ConstantTimeCompare(got, want) == 1
}

// dummyHash serve para gastar o mesmo tempo quando o usuário não existe (evita descobrir, pelo
// tempo de resposta, quais nomes de usuário existem).
var dummyHash, _ = HashPassword("senha-que-ninguem-usa-" + base64.RawStdEncoding.EncodeToString(sha256Sum("pirateflix")))

func sha256Sum(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

// BurnPasswordTime consome o custo de uma verificação de senha sem resultado útil.
func BurnPasswordTime(password string) { CheckPassword(dummyHash, password) }

// ---- tokens de sessão -----------------------------------------------------------------------

// NewToken gera 32 bytes aleatórios (base64url, 43 caracteres) e o hash SHA-256 que vai para o banco.
// O token em si só existe no aparelho do usuário.
func NewToken() (token string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token), nil
}

// HashToken é o SHA-256 do token (o token já é aleatório e longo: não precisa de hash lento).
func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}
