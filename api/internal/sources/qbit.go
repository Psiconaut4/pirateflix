package sources

import (
	"context"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// QBit usa o mecanismo de busca do qBittorrent (WebUI API v2, endpoints /api/v2/search/*) como
// provedor. O qBittorrent é usado SÓ para pesquisar: o download/streaming continua no streamer.
//
// Limitações, por desenho:
//   - A busca é por texto (Title/Year do TMDB), não por ID. Por isso cada resultado é conferido
//     contra o título, o ano e o episódio antes de virar Source (ver matchesQuery). É uma
//     heurística: aceita menos, para errar menos.
//   - Só entram resultados com magnet (o infohash sai do próprio link). Links http(s) para
//     .torrent são ignorados: obter o infohash exigiria baixar e decodificar o arquivo.
//   - Idioma de áudio e qualidade são deduzidos do nome do arquivo (heurística).
//
// Quais plugins de busca existem e quais estão ativos é configuração do próprio qBittorrent
// (ou de QBitConfig.Plugins); este código não escolhe nenhum.
type QBitConfig struct {
	BaseURL  string // ex.: http://qbittorrent:8080 (rede interna do Docker; nunca expor a WebUI)
	Username string // vazio = sem login (bypass de autenticação para a rede local, se configurado)
	Password string // vem de variável de ambiente/secret; nunca do código
	Plugins  string // "enabled" (padrão), "all" ou nomes separados por "|"
	// SearchTimeout é a janela de coleta (padrão 15 s). Ao fim dela devolve o que já chegou.
	SearchTimeout time.Duration
	PollInterval  time.Duration // padrão 500 ms
	MaxResults    int           // padrão 100
	// Debug escreve no stderr quantos resultados chegaram e por que foram descartados
	// (sem magnet, título/ano não confere). Nunca imprime senha nem links completos.
	Debug bool
}

type QBit struct {
	cfg  QBitConfig
	base string
	hc   *http.Client
}

func NewQBit(cfg QBitConfig) (*QBit, error) {
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("qbittorrent: BaseURL inválida: %q", cfg.BaseURL)
	}
	if cfg.Plugins == "" {
		cfg.Plugins = "enabled"
	}
	if cfg.SearchTimeout <= 0 {
		cfg.SearchTimeout = 15 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 500 * time.Millisecond
	}
	if cfg.MaxResults <= 0 {
		cfg.MaxResults = 100
	}
	jar, _ := cookiejar.New(nil)
	return &QBit{
		cfg:  cfg,
		base: strings.TrimRight(cfg.BaseURL, "/"),
		hc:   &http.Client{Jar: jar, Timeout: 15 * time.Second},
	}, nil
}

func (q *QBit) Name() string { return "qbittorrent" }

// Timeout: a janela de coleta mais uma folga para login, parada e devolução do resultado parcial.
func (q *QBit) Timeout() time.Duration { return q.cfg.SearchTimeout + 3*time.Second }

func (q *QBit) Search(ctx context.Context, qr Query) ([]Source, error) {
	s, _, err := q.SearchWithWarnings(ctx, qr)
	return s, err
}

// SearchWithWarnings devolve também os avisos dos próprios plugins do qBittorrent: um plugin com
// problema (ex.: sem chave de API) publica uma "linha de resultado" com a mensagem de erro e
// seeds = -1. Isso NÃO é torrent; vira aviso para o usuário em vez de sumir em silêncio.
func (q *QBit) SearchWithWarnings(ctx context.Context, qr Query) ([]Source, []string, error) {
	if strings.TrimSpace(qr.Title) == "" {
		return nil, nil, nil // busca por texto: sem título não há o que pesquisar
	}
	if err := q.login(ctx); err != nil {
		return nil, nil, err
	}

	// Só o título é obrigatório. Tipo, ano, temporada e episódio refinam a busca quando informados;
	// sem tipo, a categoria é "all" (não esconde séries nem filmes).
	pattern := qr.Title
	category := "all"
	switch qr.Type {
	case "series":
		category = "tv"
		if qr.Season > 0 && qr.Episode > 0 {
			pattern = fmt.Sprintf("%s S%02dE%02d", qr.Title, qr.Season, qr.Episode)
		}
	case "movie":
		category = "movies"
		if qr.Year > 0 {
			pattern = fmt.Sprintf("%s %d", qr.Title, qr.Year)
		}
	default:
		if qr.Year > 0 {
			pattern = fmt.Sprintf("%s %d", qr.Title, qr.Year)
		}
	}

	// Com o filtro de áudio pt-br, "dublado" entra na BUSCA (os índices só acham releases dubladas
	// quando o termo está no texto), mas não vira exigência do título na conferência dos resultados.
	if qr.AudioHint == "pt-br" && !strings.Contains(norm(pattern), " dublado ") {
		pattern += " dublado"
	}

	id, err := q.startSearch(ctx, pattern, category)
	if err != nil {
		return nil, nil, err
	}
	// Libera a busca no qBittorrent mesmo se o ctx já estiver cancelado.
	defer func() {
		bg, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		form := url.Values{"id": {strconv.Itoa(id)}}
		_, _, _ = q.raw(bg, http.MethodPost, "search/stop", form)
		_, _, _ = q.raw(bg, http.MethodPost, "search/delete", form)
	}()

	raw, err := q.collect(ctx, id)
	if err != nil {
		return nil, nil, err
	}

	var out []Source
	var warnings []string
	var noMagnet, noMatch int
	var noMagnetKinds = map[string]int{}
	var noMatchSamples, noMagnetSamples []string
	for _, r := range raw {
		hash := magnetInfoHash(r.FileURL)
		if hash == "" && r.Seeders < 0 {
			// Mensagem de um plugin, não um torrent (seeds = -1 e sem magnet).
			if len(warnings) < 5 {
				warnings = append(warnings, truncateRunes(strings.TrimSpace(r.FileName), 300))
			}
			continue
		}
		if hash == "" {
			noMagnet++
			noMagnetKinds[linkKind(r.FileURL)]++
			if len(noMagnetSamples) < 5 {
				noMagnetSamples = append(noMagnetSamples, fmt.Sprintf("%s (seeds=%d, link=%s, site=%s)",
					r.FileName, r.Seeders, hostOf(r.FileURL), hostOf(r.SiteURL)))
			}
			continue
		}
		if !matchesQuery(r.FileName, qr) {
			noMatch++
			if len(noMatchSamples) < 5 {
				noMatchSamples = append(noMatchSamples, r.FileName)
			}
			continue
		}
		size := r.FileSize
		if size < 0 {
			size = 0 // o qBittorrent usa -1 para tamanho desconhecido
		}
		langs, inferred := parseLanguages(r.FileName)
		out = append(out, Source{
			Provider:     q.Name(),
			Title:        r.FileName,
			Year:         qr.Year,
			AudioLangs:   langs,
			LangInferred: inferred,
			Quality:      guessQuality(r.FileName),
			Codec:        guessCodec(r.FileName),
			SizeBytes:    size,
			Seeds:        r.Seeders,
			InfoHash:     hash,
			Magnet:       r.FileURL,
		})
	}
	if q.cfg.Debug {
		fmt.Fprintf(os.Stderr, "[qbit] pattern=%q recebidos=%d aceitos=%d sem_magnet=%d %v titulo_ou_ano_nao_confere=%d avisos_de_plugin=%d\n",
			pattern, len(raw), len(out), noMagnet, noMagnetKinds, noMatch, len(warnings))
		for _, n := range noMatchSamples {
			fmt.Fprintf(os.Stderr, "[qbit]   descartado (título/ano): %s\n", n)
		}
		for _, n := range noMagnetSamples {
			fmt.Fprintf(os.Stderr, "[qbit]   descartado (sem magnet): %s\n", n)
		}
	}
	// Nada utilizável, mas houve resultados sem magnet: avisa o motivo em vez de parecer "sem resultados".
	if len(out) == 0 && noMagnet > 0 {
		return nil, warnings, fmt.Errorf("%d resultado(s) recebido(s), mas %d sem magnet (links http de .torrent ainda não são suportados) e %d não conferem com o título/ano",
			len(raw), noMagnet, noMatch)
	}
	return out, warnings, nil
}

func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// hostOf devolve só o domínio de uma URL (sem caminho nem parâmetros), para o diagnóstico.
func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "-"
	}
	return u.Host
}

// linkKind classifica o link só para o diagnóstico (nunca devolve o link em si).
func linkKind(link string) string {
	l := strings.ToLower(link)
	switch {
	case strings.HasPrefix(l, "magnet:"):
		return "magnet-invalido"
	case strings.HasPrefix(l, "http://"), strings.HasPrefix(l, "https://"):
		return "link-http"
	case l == "":
		return "vazio"
	}
	return "outro"
}

// ---- WebUI API ------------------------------------------------------------------------------

type qbResult struct {
	FileName string `json:"fileName"`
	FileSize int64  `json:"fileSize"`
	FileURL  string `json:"fileUrl"`
	Seeders  int    `json:"nbSeeders"`
	SiteURL  string `json:"siteUrl"` // só para o diagnóstico (de qual site/plugin veio)
}

// raw faz a chamada e devolve corpo + status. O Referer é exigido pela proteção CSRF da WebUI.
func (q *QBit) raw(ctx context.Context, method, path string, form url.Values) ([]byte, int, error) {
	u := q.base + "/api/v2/" + path
	var body io.Reader
	if method == http.MethodPost {
		body = strings.NewReader(form.Encode())
	} else if len(form) > 0 {
		u += "?" + form.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Referer", q.base)
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	resp, err := q.hc.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("qbittorrent %s: %w", path, err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	return b, resp.StatusCode, err
}

func (q *QBit) login(ctx context.Context) error {
	if q.cfg.Username == "" {
		return nil
	}
	b, status, err := q.raw(ctx, http.MethodPost, "auth/login",
		url.Values{"username": {q.cfg.Username}, "password": {q.cfg.Password}})
	if err != nil {
		return err
	}
	// Sucesso: 204 sem corpo (qBittorrent 5.x, confirmado na v5.3.1) ou 200 com "Ok." (versões
	// antigas). Falha: 401 (credenciais), 403 (IP banido) ou 200 com "Fails.". A senha nunca entra
	// na mensagem de erro.
	ok := status == http.StatusNoContent || (status == http.StatusOK && strings.TrimSpace(string(b)) == "Ok.")
	if !ok {
		return fmt.Errorf("qbittorrent: login recusado (HTTP %d)", status)
	}
	return nil
}

func (q *QBit) startSearch(ctx context.Context, pattern, category string) (int, error) {
	b, status, err := q.raw(ctx, http.MethodPost, "search/start", url.Values{
		"pattern": {pattern}, "category": {category}, "plugins": {q.cfg.Plugins},
	})
	if err != nil {
		return 0, err
	}
	if status != http.StatusOK {
		return 0, fmt.Errorf("qbittorrent: search/start HTTP %d: %s", status, strings.TrimSpace(string(b)))
	}
	var r struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(b, &r); err != nil || r.ID == 0 {
		return 0, errors.New("qbittorrent: resposta inesperada de search/start")
	}
	return r.ID, nil
}

// collect consulta os resultados até a busca terminar, atingir MaxResults ou fechar a janela
// de coleta; nos dois últimos casos devolve o que já chegou (resultado parcial, sem erro).
func (q *QBit) collect(ctx context.Context, id int) ([]qbResult, error) {
	window := time.NewTimer(q.cfg.SearchTimeout)
	defer window.Stop()
	for {
		b, status, err := q.raw(ctx, http.MethodGet, "search/results", url.Values{
			"id": {strconv.Itoa(id)}, "limit": {strconv.Itoa(q.cfg.MaxResults)}, "offset": {"0"},
		})
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("qbittorrent: search/results HTTP %d", status)
		}
		var r struct {
			Results []qbResult `json:"results"`
			Status  string     `json:"status"`
		}
		if err := json.Unmarshal(b, &r); err != nil {
			return nil, fmt.Errorf("qbittorrent: search/results: %w", err)
		}
		if r.Status != "Running" || len(r.Results) >= q.cfg.MaxResults {
			return r.Results, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-window.C:
			return r.Results, nil
		case <-time.After(q.cfg.PollInterval):
		}
	}
}

// ---- normalização e conferência dos resultados -----------------------------------------------

// magnetInfoHash extrai o infohash (40 hex) de um magnet; aceita também o formato base32 (32
// caracteres). Devolve "" para qualquer coisa que não seja um magnet válido.
func magnetInfoHash(link string) string {
	if !strings.HasPrefix(strings.ToLower(link), "magnet:?") {
		return ""
	}
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	for _, xt := range u.Query()["xt"] {
		h, ok := strings.CutPrefix(strings.ToLower(xt), "urn:btih:")
		if !ok {
			continue
		}
		switch len(h) {
		case 40:
			if hashRe.MatchString(h) {
				return h
			}
		case 32:
			if raw, err := base32.StdEncoding.DecodeString(strings.ToUpper(h)); err == nil && len(raw) == 20 {
				return hex.EncodeToString(raw)
			}
		}
	}
	return ""
}

var nonAlnum = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// norm deixa só letras/números em minúsculas, separados por um espaço, com espaço nas pontas:
// "Sintel.2010.1080p" -> " sintel 2010 1080p ". Assim Contains(" sintel ") respeita fronteira de palavra.
func norm(s string) string {
	return " " + strings.TrimSpace(nonAlnum.ReplaceAllString(strings.ToLower(s), " ")) + " "
}

// matchesQuery confere se o nome do arquivo é mesmo do filme/episódio pedido. Filme: título
// (ou título alternativo) e, quando há ano, o ano. Série: título e o episódio (SxxEyy ou 1x02),
// ou a temporada inteira quando não há episódio.
func matchesQuery(fileName string, q Query) bool {
	n := norm(fileName)
	titleOK := false
	for _, t := range append([]string{q.Title}, q.AltTitles...) {
		if titleWordsIn(n, t) {
			titleOK = true
			break
		}
	}
	if !titleOK {
		return false
	}
	if q.Type == "series" {
		switch {
		case q.Season > 0 && q.Episode > 0:
			return strings.Contains(n, fmt.Sprintf(" s%02de%02d ", q.Season, q.Episode)) ||
				strings.Contains(n, fmt.Sprintf(" %dx%02d ", q.Season, q.Episode))
		case q.Season > 0:
			return strings.Contains(n, fmt.Sprintf(" s%02d ", q.Season)) ||
				strings.Contains(n, fmt.Sprintf(" season %d ", q.Season))
		}
		return true
	}
	if q.Year > 0 {
		return strings.Contains(n, " "+strconv.Itoa(q.Year)+" ")
	}
	return true
}

// titleWordsIn: TODAS as palavras do título aparecem no nome (n já normalizado), em qualquer ordem.
// Antes exigia a frase inteira em sequência, o que descartava "American Pie 2 (2001) ... dublado"
// para a busca "american pie dublado": o usuário digita palavras, não o nome exato da release.
func titleWordsIn(n, title string) bool {
	words := strings.Fields(norm(title))
	if len(words) == 0 {
		return false
	}
	for _, w := range words {
		if !strings.Contains(n, " "+w+" ") {
			return false
		}
	}
	return true
}

var (
	reQ2160 = regexp.MustCompile(` (2160p|4k|uhd) `)
	reQ1080 = regexp.MustCompile(` 1080[pi] `)
	reQ720  = regexp.MustCompile(` 720p `)
	reQ480  = regexp.MustCompile(` 480p `)
)

func guessQuality(name string) Quality {
	n := norm(name)
	switch {
	case reQ2160.MatchString(n):
		return Quality2160p
	case reQ1080.MatchString(n):
		return Quality1080p
	case reQ720.MatchString(n):
		return Quality720p
	case reQ480.MatchString(n):
		return Quality480p
	}
	return QualityUnknown
}

var (
	reHEVC = regexp.MustCompile(` (x265|h265|hevc) `)
	reAVC  = regexp.MustCompile(` (x264|h264|avc) `)
	reAV1  = regexp.MustCompile(` av1 `)
)

func guessCodec(name string) string {
	n := norm(name)
	switch {
	case reHEVC.MatchString(n):
		return "hevc"
	case reAVC.MatchString(n):
		return "h264"
	case reAV1.MatchString(n):
		return "av1"
	}
	return ""
}
