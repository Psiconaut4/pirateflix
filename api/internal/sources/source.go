// Package sources implementa o modelo de fontes plugável do plan.md (seções 10.1 e 10.1.1):
// cada provedor busca por ID (nunca por texto livre) e devolve fontes normalizadas; o
// Aggregator consulta todos em paralelo e devolve uma lista deduplicada e ranqueada.
package sources

import (
	"context"
	"regexp"
	"strings"
)

type Quality string

const (
	QualityUnknown Quality = ""
	Quality480p    Quality = "480p"
	Quality720p    Quality = "720p"
	Quality1080p   Quality = "1080p"
	Quality2160p   Quality = "2160p" // 4K
)

var qualityRank = map[Quality]int{
	QualityUnknown: 0, Quality480p: 1, Quality720p: 2, Quality1080p: 3, Quality2160p: 4,
}

// Query identifica o que se procura. Pelo menos TMDBID ou IMDbID é obrigatório.
type Query struct {
	TMDBID  int
	IMDbID  string // ex.: "tt1234567"
	Type    string // "movie" ou "series"
	Season  int    // só para séries
	Episode int    // só para séries
	// Title, AltTitles e Year vêm do TMDB e só são usados por provedores que buscam por texto
	// (ex.: QBit), que precisam deles para pesquisar e para conferir se o resultado é o filme certo.
	Title     string
	AltTitles []string // ex.: título original
	Year      int
	// AudioHint ("pt-br" ou "en") ajusta o TEXTO da busca: os índices só acham releases dubladas
	// quando "dublado" está na pesquisa. Não vira exigência de título. Entra na chave de cache.
	AudioHint string
	// PreferredLangs (códigos curtos, ex.: "pt-br", "en") só afeta o ranking, não a busca:
	// por isso não entra na chave de cache.
	PreferredLangs []string
}

// Source é o formato comum para todos os provedores.
type Source struct {
	Provider   string   `json:"provider"`
	Title      string   `json:"title"`
	Year       int      `json:"year,omitempty"`
	AudioLangs []string `json:"audio_langs,omitempty"` // minúsculas, ex.: ["pt-br","en"]
	// LangInferred: o idioma foi deduzido (ex.: nenhuma marca no nome), não declarado pela fonte.
	LangInferred bool `json:"lang_inferred,omitempty"`
	// Risk e RiskReasons vêm da análise do nome/tamanho (release.go), aplicada a TODO provedor.
	Risk        Risk     `json:"risk"`
	RiskReasons []string `json:"risk_reasons,omitempty"`
	Quality     Quality  `json:"quality,omitempty"`
	Codec       string   `json:"codec,omitempty"`
	SizeBytes   int64    `json:"size_bytes,omitempty"`
	Seeds       int      `json:"seeds"`
	InfoHash    string   `json:"infohash"` // 40 hex minúsculos
	Magnet      string   `json:"magnet,omitempty"`
}

// Provider é a única coisa que um novo indexador precisa implementar.
type Provider interface {
	Name() string
	// Search deve respeitar o ctx (o Aggregator aplica o timeout por provedor).
	Search(ctx context.Context, q Query) ([]Source, error)
}

var hashRe = regexp.MustCompile(`^[0-9a-f]{40}$`)

// normalize padroniza campos e devolve false se a fonte deve ser descartada
// (filtro de saúde: infohash inválido ou sem seeds).
func (s *Source) normalize(provider string) bool {
	s.InfoHash = strings.ToLower(strings.TrimSpace(s.InfoHash))
	if !hashRe.MatchString(s.InfoHash) || s.Seeds <= 0 {
		return false
	}
	if s.Provider == "" {
		s.Provider = provider
	}
	if s.Magnet == "" {
		s.Magnet = "magnet:?xt=urn:btih:" + s.InfoHash
	}
	for i, l := range s.AudioLangs {
		s.AudioLangs[i] = strings.ToLower(strings.TrimSpace(l))
	}
	return true
}
