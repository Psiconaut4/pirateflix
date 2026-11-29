package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Prowlarr consulta o Prowlarr diretamente (API v1, GET /api/v1/search). Ao contrário do plugin
// "prowlarr" do qBittorrent (que devolve links .torrent, descartados por não terem magnet), a API
// do Prowlarr devolve infoHash e magnetUrl estruturados, além de seeders e tamanho.
//
// Como o QBit, a busca é por TEXTO (título do TMDB + ano ou SxxEyy); cada resultado é conferido
// com matchesQuery. Quais indexadores existem é configuração do próprio Prowlarr (escolha do
// operador). A chave de API só vai no cabeçalho X-Api-Key e nunca entra em log nem em erro.
type ProwlarrConfig struct {
	BaseURL string // ex.: http://prowlarr:9696 (rede interna do Docker)
	APIKey  string // vem de variável de ambiente; nunca do código
	// SearchTimeout limita a consulta (o Prowlarr consulta os indexadores em paralelo). Padrão 15 s.
	SearchTimeout time.Duration
	MaxResults    int // padrão 100
	// Debug escreve no stderr quantos resultados chegaram e por que foram descartados.
	Debug bool
}

type Prowlarr struct {
	cfg  ProwlarrConfig
	base string
	hc   *http.Client
}

func NewProwlarr(cfg ProwlarrConfig) (*Prowlarr, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("prowlarr: BaseURL inválida: %q", cfg.BaseURL)
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, fmt.Errorf("prowlarr: APIKey vazia")
	}
	if cfg.SearchTimeout <= 0 {
		cfg.SearchTimeout = 15 * time.Second
	}
	if cfg.MaxResults <= 0 {
		cfg.MaxResults = 100
	}
	return &Prowlarr{
		cfg:  cfg,
		base: strings.TrimRight(cfg.BaseURL, "/"),
		hc:   &http.Client{Timeout: cfg.SearchTimeout + 2*time.Second},
	}, nil
}

func (p *Prowlarr) Name() string { return "prowlarr" }

// Timeout: janela da consulta mais uma folga.
func (p *Prowlarr) Timeout() time.Duration { return p.cfg.SearchTimeout + 3*time.Second }

type prowlarrResult struct {
	Title    string `json:"title"`
	Size     int64  `json:"size"`
	Seeders  int    `json:"seeders"`
	InfoHash string `json:"infoHash"`
	Magnet   string `json:"magnetUrl"`
	Indexer  string `json:"indexer"`
}

func (p *Prowlarr) Search(ctx context.Context, qr Query) ([]Source, error) {
	if strings.TrimSpace(qr.Title) == "" {
		return nil, nil // busca por texto: sem título não há o que pesquisar
	}

	query := qr.Title
	var category string
	switch qr.Type {
	case "series":
		category = "5000" // TV
		if qr.Season > 0 && qr.Episode > 0 {
			query = fmt.Sprintf("%s S%02dE%02d", qr.Title, qr.Season, qr.Episode)
		}
	case "movie":
		category = "2000" // Filmes
		if qr.Year > 0 {
			query = fmt.Sprintf("%s %d", qr.Title, qr.Year)
		}
	default:
		if qr.Year > 0 {
			query = fmt.Sprintf("%s %d", qr.Title, qr.Year)
		}
	}
	// Mesma regra do QBit: com o filtro pt-br, "dublado" entra na busca, não na conferência.
	if qr.AudioHint == "pt-br" && !strings.Contains(norm(query), " dublado ") {
		query += " dublado"
	}

	v := url.Values{
		"query": {query},
		"type":  {"search"},
		"limit": {strconv.Itoa(p.cfg.MaxResults)},
	}
	if category != "" {
		v.Set("categories", category)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/api/v1/search?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", p.cfg.APIKey)
	resp, err := p.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("prowlarr: falha na consulta: %s", errKind(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("prowlarr: chave de API recusada (HTTP %d)", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("prowlarr: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("prowlarr: leitura da resposta: %s", errKind(err))
	}
	var raw []prowlarrResult
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("prowlarr: resposta inesperada")
	}

	var out []Source
	var noHash, noMatch int
	for _, r := range raw {
		hash := strings.ToLower(strings.TrimSpace(r.InfoHash))
		if !hashRe.MatchString(hash) {
			hash = magnetInfoHash(r.Magnet)
		}
		if hash == "" {
			noHash++
			continue
		}
		if !matchesQuery(r.Title, qr) {
			noMatch++
			continue
		}
		size := r.Size
		if size < 0 {
			size = 0
		}
		magnet := r.Magnet
		if !strings.HasPrefix(strings.ToLower(magnet), "magnet:?") {
			magnet = "" // normalize monta o magnet a partir do infohash
		}
		langs, inferred := parseLanguages(r.Title)
		out = append(out, Source{
			Provider:     p.Name(),
			Title:        r.Title,
			Year:         qr.Year,
			AudioLangs:   langs,
			LangInferred: inferred,
			Quality:      guessQuality(r.Title),
			Codec:        guessCodec(r.Title),
			SizeBytes:    size,
			Seeds:        r.Seeders,
			InfoHash:     hash,
			Magnet:       magnet,
		})
	}
	if p.cfg.Debug {
		fmt.Fprintf(os.Stderr, "[prowlarr] query=%q recebidos=%d aceitos=%d sem_infohash=%d titulo_ou_ano_nao_confere=%d\n",
			query, len(raw), len(out), noHash, noMatch)
	}
	return out, nil
}

// errKind resume o erro de rede sem expor URL nem cabeçalhos.
func errKind(err error) string {
	switch {
	case strings.Contains(err.Error(), "context deadline exceeded"), strings.Contains(err.Error(), "Client.Timeout"):
		return "tempo esgotado"
	case strings.Contains(err.Error(), "context canceled"):
		return "cancelada"
	}
	return "sem conexão com o Prowlarr"
}
