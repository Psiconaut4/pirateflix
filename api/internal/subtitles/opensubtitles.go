package subtitles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cliente mínimo da API REST do OpenSubtitles (opensubtitles.com), plan.md seção 10.2.
//
//	POST /login      (usuário e senha) -> token Bearer, válido por ~24 h
//	GET  /subtitles  (tmdb_id ou parent_tmdb_id+season+episode, languages)  -> candidatas; NÃO gasta cota
//	POST /download   (file_id) -> link temporário do .srt; ISTO gasta a cota diária de downloads
//
// A chave, o usuário e a senha vêm do ambiente e NUNCA entram em log nem em mensagem de erro.
// Os nomes de campos seguem a documentação pública da API (v1); conferir com a conta real antes de
// confiar (plan.md 12.12).

var (
	ErrNotConfigured = errors.New("opensubtitles: não configurado")
	ErrRateLimited   = errors.New("opensubtitles: limite de requisições (aguarde)")
	ErrQuota         = errors.New("opensubtitles: cota de downloads esgotada")
)

const (
	osHost       = "https://api.opensubtitles.com"
	osUserAgent  = "Pirateflix v1.0"
	osMaxSRTSize = 2 << 20 // uma legenda tem poucas centenas de KB
)

type OpenSubtitles struct {
	apiKey, user, pass string
	host               string // sobrescrito nos testes
	hc                 *http.Client

	mu           sync.Mutex
	token        string
	tokenAt      time.Time
	backoffUntil time.Time
}

// NewOpenSubtitles devolve nil quando falta algum dos três valores (recurso desligado).
func NewOpenSubtitles(apiKey, user, pass string) *OpenSubtitles {
	if apiKey == "" || user == "" || pass == "" {
		return nil
	}
	return &OpenSubtitles{apiKey: apiKey, user: user, pass: pass, host: osHost,
		hc: &http.Client{Timeout: 15 * time.Second}}
}

// Candidate é uma legenda encontrada. Lang no formato da API ("pt-BR", "pt-PT", "en").
type Candidate struct {
	FileID          int
	Lang            string
	Release         string
	Downloads       int
	HearingImpaired bool
}

type SearchQuery struct {
	Type    string // "movie" ou "tv"
	TMDBID  int    // filme: id do filme; série: id da SÉRIE
	Season  int
	Episode int
	Langs   []string // ex.: "pt-br", "pt-pt", "en"
}

func (o *OpenSubtitles) do(ctx context.Context, method, path string, q url.Values, body any, bearer string, out any) error {
	o.mu.Lock()
	wait := time.Until(o.backoffUntil)
	o.mu.Unlock()
	if wait > 0 {
		return ErrRateLimited
	}
	u := o.host + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Api-Key", o.apiKey)
	req.Header.Set("User-Agent", osUserAgent)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := o.hc.Do(req)
	if err != nil {
		return fmt.Errorf("opensubtitles: falha de rede (%s)", netKind(err))
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests:
		d := 10 * time.Second
		if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 && n < 300 {
			d = time.Duration(n) * time.Second
		}
		o.mu.Lock()
		o.backoffUntil = time.Now().Add(d)
		o.mu.Unlock()
		return ErrRateLimited
	case http.StatusNotAcceptable: // 406: cota de downloads esgotada
		return ErrQuota
	case http.StatusUnauthorized:
		o.mu.Lock()
		o.token = "" // força novo login
		o.mu.Unlock()
		return fmt.Errorf("opensubtitles: não autorizado (HTTP 401)")
	default:
		return fmt.Errorf("opensubtitles: HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
		return errors.New("opensubtitles: resposta inválida")
	}
	return nil
}

// netKind resume o erro de rede sem expor a URL.
func netKind(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "tempo esgotado"
	case errors.Is(err, context.Canceled):
		return "cancelado"
	}
	return "conexão"
}

func (o *OpenSubtitles) login(ctx context.Context) (string, error) {
	o.mu.Lock()
	if o.token != "" && time.Since(o.tokenAt) < 20*time.Hour {
		t := o.token
		o.mu.Unlock()
		return t, nil
	}
	o.mu.Unlock()
	var out struct {
		Token string `json:"token"`
	}
	if err := o.do(ctx, http.MethodPost, "/api/v1/login", nil, map[string]string{"username": o.user, "password": o.pass}, "", &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", errors.New("opensubtitles: login sem token")
	}
	o.mu.Lock()
	o.token, o.tokenAt = out.Token, time.Now()
	o.mu.Unlock()
	return out.Token, nil
}

// Search lista candidatas (não gasta cota de download).
func (o *OpenSubtitles) Search(ctx context.Context, sq SearchQuery) ([]Candidate, error) {
	if o == nil {
		return nil, ErrNotConfigured
	}
	q := url.Values{}
	if sq.Type == "tv" {
		q.Set("type", "episode")
		q.Set("parent_tmdb_id", strconv.Itoa(sq.TMDBID))
		q.Set("season_number", strconv.Itoa(sq.Season))
		q.Set("episode_number", strconv.Itoa(sq.Episode))
	} else {
		q.Set("type", "movie")
		q.Set("tmdb_id", strconv.Itoa(sq.TMDBID))
	}
	q.Set("languages", strings.ToLower(strings.Join(sq.Langs, ",")))
	var out struct {
		Data []struct {
			Attributes struct {
				Language        string `json:"language"`
				DownloadCount   int    `json:"download_count"`
				HearingImpaired bool   `json:"hearing_impaired"`
				Release         string `json:"release"`
				Files           []struct {
					FileID int `json:"file_id"`
				} `json:"files"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := o.do(ctx, http.MethodGet, "/api/v1/subtitles", q, nil, "", &out); err != nil {
		return nil, err
	}
	var res []Candidate
	for _, d := range out.Data {
		a := d.Attributes
		if len(a.Files) == 0 || a.Files[0].FileID == 0 {
			continue
		}
		res = append(res, Candidate{FileID: a.Files[0].FileID, Lang: a.Language, Release: a.Release,
			Downloads: a.DownloadCount, HearingImpaired: a.HearingImpaired})
	}
	return res, nil
}

// Download baixa o .srt (GASTA cota). O link devolvido é temporário e dispensa autenticação.
func (o *OpenSubtitles) Download(ctx context.Context, fileID int) ([]byte, error) {
	if o == nil {
		return nil, ErrNotConfigured
	}
	tok, err := o.login(ctx)
	if err != nil {
		return nil, err
	}
	var out struct {
		Link string `json:"link"`
	}
	if err := o.do(ctx, http.MethodPost, "/api/v1/download", nil, map[string]any{"file_id": fileID, "sub_format": "srt"}, tok, &out); err != nil {
		return nil, err
	}
	u, err := url.Parse(out.Link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, errors.New("opensubtitles: link de download inválido")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, out.Link, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", osUserAgent)
	resp, err := o.hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("opensubtitles: falha ao baixar (%s)", netKind(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("opensubtitles: download HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, osMaxSRTSize+1))
	if err != nil || len(b) > osMaxSRTSize {
		return nil, errors.New("opensubtitles: legenda grande demais ou ilegível")
	}
	return b, nil
}

// BestPerLang escolhe UMA candidata por idioma canônico ("pt", "en"). Preferência: sem marcação
// para surdos, português do Brasil sobre Portugal, mais baixada. canon converte "pt-BR" -> "pt".
func BestPerLang(cands []Candidate, canon func(string) string) map[string]Candidate {
	sorted := append([]Candidate(nil), cands...)
	score := func(c Candidate) int {
		s := 0
		if !c.HearingImpaired {
			s += 1_000_000
		}
		if strings.EqualFold(c.Lang, "pt-br") {
			s += 500_000
		}
		return s + c.Downloads
	}
	sort.SliceStable(sorted, func(i, j int) bool { return score(sorted[i]) > score(sorted[j]) })
	out := map[string]Candidate{}
	for _, c := range sorted {
		l := canon(c.Lang)
		if _, ok := out[l]; !ok && l != "" {
			out[l] = c
		}
	}
	return out
}
