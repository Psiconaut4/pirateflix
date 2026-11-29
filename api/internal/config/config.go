// Package config lê a configuração do serviço api só de variáveis de ambiente.
// Nenhum valor secreto é impresso nem devolvido em mensagens de erro: só os NOMES das variáveis.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Addr         string        // ADDR: onde a api escuta (padrão :8080)
	DatabaseURL  string        // DATABASE_URL (obrigatória)
	TMDBKey      string        // TMDB_API_KEY: a chave nunca sai da api
	StreamSecret []byte        // STREAM_SECRET (obrigatória): chave HMAC das URLs assinadas
	StreamTTL    time.Duration // STREAM_URL_TTL_MIN (padrão 240 min)
	AdminUser    string        // ADMIN_USER (padrão "admin")
	AdminPass    string        // ADMIN_PASSWORD: cria o primeiro admin se não houver perfis
	StreamerURL  string        // STREAMER_URL (padrão http://streamer:8080)

	// TrustedProxyHops: quantos proxies reversos (que ACRESCENTAM ao X-Forwarded-For) ficam entre o
	// cliente e a api. Padrão 2 (proxy do Coolify + nginx do serviço web). Usado só para descobrir o
	// IP do cliente no limite de tentativas de login.
	TrustedProxyHops int
}

// minSecretLen: STREAM_SECRET curta demais enfraquece o HMAC.
const minSecretLen = 16

func getenv(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

// Load lê e valida o ambiente.
func Load() (Config, error) {
	c := Config{
		Addr:        getenv("ADDR", ":8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		TMDBKey:     strings.TrimSpace(os.Getenv("TMDB_API_KEY")),
		AdminUser:   getenv("ADMIN_USER", "admin"),
		AdminPass:   os.Getenv("ADMIN_PASSWORD"),
		StreamerURL: strings.TrimRight(getenv("STREAMER_URL", "http://streamer:8080"), "/"),
	}
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL não definida"))
	}
	secret := strings.TrimSpace(os.Getenv("STREAM_SECRET"))
	if len(secret) < minSecretLen {
		errs = append(errs, fmt.Errorf("STREAM_SECRET não definida ou curta demais (mínimo %d caracteres)", minSecretLen))
	}
	c.StreamSecret = []byte(secret)

	ttl, err := intEnv("STREAM_URL_TTL_MIN", 240)
	if err != nil || ttl < 1 {
		errs = append(errs, errors.New("STREAM_URL_TTL_MIN inválida (inteiro de minutos maior que zero)"))
		ttl = 240
	}
	c.StreamTTL = time.Duration(ttl) * time.Minute

	hops, err := intEnv("TRUSTED_PROXY_HOPS", 2)
	if err != nil || hops < 0 || hops > 10 {
		errs = append(errs, errors.New("TRUSTED_PROXY_HOPS inválida (inteiro de 0 a 10)"))
		hops = 2
	}
	c.TrustedProxyHops = hops

	return c, errors.Join(errs...)
}

func intEnv(k string, def int) (int, error) {
	v := strings.TrimSpace(os.Getenv(k))
	if v == "" {
		return def, nil
	}
	return strconv.Atoi(v)
}
