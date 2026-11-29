// Package catalog é o cliente da API do TMDB (plan.md, seção 12.2): metadados em pt-BR com fallback
// em inglês, cache em memória com TTL. A chave do TMDB vive só aqui e NUNCA é registrada em log nem
// devolvida em erros (o texto de erro do net/http cita a URL, que levaria a chave: por isso os erros
// de rede são reescritos).
//
// Os valores devolvidos por este pacote são compartilhados com o cache: tratar como somente leitura.
package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrNotConfigured = errors.New("catálogo não configurado (TMDB_API_KEY ausente)")
	ErrNotFound      = errors.New("título não encontrado no catálogo")
	ErrUnavailable   = errors.New("catálogo indisponível")
)

const (
	langPrimary  = "pt-BR"
	langFallback = "en-US"
	apiBase      = "https://api.themoviedb.org/3"

	ttlHome   = 30 * time.Minute
	ttlSearch = 10 * time.Minute
	ttlDetail = 12 * time.Hour
	ttlSeason = 6 * time.Hour

	maxCacheEntries = 3000
)

// ---- tipos devolvidos (formato do contrato, seção 12.2) ---------------------------------------

type Item struct {
	ID       int      `json:"id"`
	Type     string   `json:"type"` // "movie" ou "tv"
	Title    string   `json:"title"`
	Year     *int     `json:"year"`
	Poster   *string  `json:"poster"`
	Backdrop *string  `json:"backdrop"`
	Overview string   `json:"overview"`
	Rating   *float64 `json:"rating"`
}

type CastMember struct {
	Name      string `json:"name"`
	Character string `json:"character"`
}

type SeasonSummary struct {
	Number       int    `json:"number"`
	Name         string `json:"name"`
	EpisodeCount int    `json:"episode_count"`
}

type Detail struct {
	Item
	OriginalTitle string          `json:"original_title"`
	RuntimeMin    *int            `json:"runtime_min"`
	Genres        []string        `json:"genres"`
	Cast          []CastMember    `json:"cast"`
	Seasons       []SeasonSummary `json:"seasons,omitempty"` // só série; temporada 0 (especiais) ignorada
	IMDbID        string          `json:"-"`                 // interno: usado pela busca de fontes
}

type Row struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Items []Item `json:"items"`
}

type Home struct {
	Hero Item  `json:"hero"`
	Rows []Row `json:"rows"`
}

type Episode struct {
	Number     int     `json:"number"`
	Name       string  `json:"name"`
	Overview   string  `json:"overview"`
	Still      *string `json:"still"`
	RuntimeMin *int    `json:"runtime_min"`
	AirDate    *string `json:"air_date"`
}

type Season struct {
	Number   int       `json:"number"`
	Name     string    `json:"name"`
	Episodes []Episode `json:"episodes"`
}

// ---- cliente --------------------------------------------------------------------------------

type Client struct {
	key    string
	bearer bool // chave v4 (token JWT) vai no cabeçalho; chave v3 vai no parâmetro api_key
	base   string
	hc     *http.Client
	sem    chan struct{} // limita chamadas simultâneas ao TMDB
	now    func() time.Time

	mu    sync.Mutex
	cache map[string]cacheEntry
}

type cacheEntry struct {
	v       any
	expires time.Time
}

// New aceita a chave v3 (32 hex) ou o token de leitura v4 (começa com "eyJ"). Chave vazia: o
// catálogo responde ErrNotConfigured.
func New(key string) *Client {
	key = strings.TrimSpace(key)
	return &Client{
		key:    key,
		bearer: strings.HasPrefix(key, "eyJ"),
		base:   apiBase,
		hc:     &http.Client{Timeout: 12 * time.Second},
		sem:    make(chan struct{}, 8),
		now:    time.Now,
		cache:  map[string]cacheEntry{},
	}
}

func (c *Client) Configured() bool { return c.key != "" }

// cached devolve o valor em cache ou o calcula. Erros não vão para o cache.
func cached[T any](c *Client, key string, ttl time.Duration, fn func() (T, error)) (T, error) {
	c.mu.Lock()
	if e, ok := c.cache[key]; ok && c.now().Before(e.expires) {
		if v, ok := e.v.(T); ok {
			c.mu.Unlock()
			return v, nil
		}
	}
	c.mu.Unlock()

	v, err := fn()
	if err != nil {
		var zero T
		return zero, err
	}
	c.mu.Lock()
	if len(c.cache) >= maxCacheEntries {
		now := c.now()
		for k, e := range c.cache {
			if !now.Before(e.expires) {
				delete(c.cache, k)
			}
		}
		// ainda cheio (tudo válido): descarta um pedaço qualquer; é só cache
		for k := range c.cache {
			if len(c.cache) < maxCacheEntries*9/10 {
				break
			}
			delete(c.cache, k)
		}
	}
	c.cache[key] = cacheEntry{v: v, expires: c.now().Add(ttl)}
	c.mu.Unlock()
	return v, nil
}

// get faz a chamada ao TMDB e decodifica o JSON em out.
func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	if c.key == "" {
		return ErrNotConfigured
	}
	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return ctx.Err()
	}
	if params == nil {
		params = url.Values{}
	}
	if !c.bearer {
		params.Set("api_key", c.key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path+"?"+params.Encode(), nil)
	if err != nil {
		return ErrUnavailable
	}
	req.Header.Set("Accept", "application/json")
	if c.bearer {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		// *url.Error cita a URL inteira (com api_key): devolve só a causa.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode == http.StatusUnauthorized:
		return fmt.Errorf("%w: chave do TMDB recusada (HTTP 401)", ErrUnavailable)
	case resp.StatusCode >= 400:
		return fmt.Errorf("%w: HTTP %d", ErrUnavailable, resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return fmt.Errorf("%w: resposta inválida", ErrUnavailable)
	}
	return nil
}

// ---- conversões -----------------------------------------------------------------------------

type rawItem struct {
	ID           int     `json:"id"`
	MediaType    string  `json:"media_type"`
	Title        string  `json:"title"`
	Name         string  `json:"name"`
	ReleaseDate  string  `json:"release_date"`
	FirstAirDate string  `json:"first_air_date"`
	PosterPath   *string `json:"poster_path"`
	BackdropPath *string `json:"backdrop_path"`
	Overview     string  `json:"overview"`
	VoteAverage  float64 `json:"vote_average"`
	VoteCount    int     `json:"vote_count"`
}

func nonEmpty(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

func yearOf(date string) *int {
	if len(date) < 4 {
		return nil
	}
	y, err := strconv.Atoi(date[:4])
	if err != nil || y < 1850 {
		return nil
	}
	return &y
}

func ratingOf(avg float64, votes int) *float64 {
	if votes <= 0 || avg <= 0 {
		return nil
	}
	r := math.Round(avg*10) / 10
	return &r
}

// item converte; typ vazio usa o media_type do próprio resultado (busca "multi" e trending).
func (r rawItem) item(typ string) (Item, bool) {
	if typ == "" {
		typ = r.MediaType
	}
	if typ != "movie" && typ != "tv" {
		return Item{}, false // pessoas e outros tipos
	}
	title, date := r.Title, r.ReleaseDate
	if typ == "tv" {
		title, date = r.Name, r.FirstAirDate
	}
	if r.ID <= 0 || strings.TrimSpace(title) == "" {
		return Item{}, false
	}
	return Item{ID: r.ID, Type: typ, Title: title, Year: yearOf(date), Poster: nonEmpty(r.PosterPath),
		Backdrop: nonEmpty(r.BackdropPath), Overview: r.Overview, Rating: ratingOf(r.VoteAverage, r.VoteCount)}, true
}

type rawList struct {
	Results []rawItem `json:"results"`
}

func itemsOf(list rawList, typ string, needPoster bool) []Item {
	out := make([]Item, 0, len(list.Results))
	for _, r := range list.Results {
		it, ok := r.item(typ)
		if !ok || (needPoster && it.Poster == nil) {
			continue
		}
		out = append(out, it)
	}
	return out
}

func lang(l string) url.Values { return url.Values{"language": {l}} }

// ---- início ---------------------------------------------------------------------------------

// Gêneros de filmes das fileiras do início (IDs do TMDB).
var genreRows = []struct {
	ID    int
	Title string
}{
	{28, "Ação"}, {35, "Comédia"}, {18, "Drama"}, {878, "Ficção científica"},
	{27, "Terror"}, {16, "Animação"}, {53, "Suspense"}, {10749, "Romance"},
}

func (c *Client) Home(ctx context.Context) (*Home, error) {
	return cached(c, "home", ttlHome, func() (*Home, error) { return c.buildHome(ctx) })
}

func (c *Client) buildHome(ctx context.Context) (*Home, error) {
	type job struct {
		id, title, path string
		typ             string
		params          url.Values
	}
	jobs := []job{
		{"trending", "Em alta", "/trending/all/week", "", lang(langPrimary)},
		{"movies-popular", "Filmes populares", "/movie/popular", "movie", lang(langPrimary)},
		{"tv-popular", "Séries populares", "/tv/popular", "tv", lang(langPrimary)},
	}
	for _, g := range genreRows {
		p := lang(langPrimary)
		p.Set("with_genres", strconv.Itoa(g.ID))
		p.Set("sort_by", "popularity.desc")
		p.Set("include_adult", "false")
		p.Set("vote_count.gte", "200")
		jobs = append(jobs, job{"genre-" + strconv.Itoa(g.ID), g.Title, "/discover/movie", "movie", p})
	}

	rows := make([]Row, len(jobs))
	errs := make([]error, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var list rawList
			if err := c.get(ctx, j.path, j.params, &list); err != nil {
				errs[i] = err
				return
			}
			rows[i] = Row{ID: j.id, Title: j.title, Items: itemsOf(list, j.typ, true)}
		}()
	}
	wg.Wait()

	home := &Home{}
	for i := range rows {
		if errs[i] == nil && len(rows[i].Items) > 0 {
			home.Rows = append(home.Rows, rows[i])
		}
	}
	if len(home.Rows) == 0 {
		for _, e := range errs {
			if e != nil {
				return nil, e
			}
		}
		return nil, ErrUnavailable
	}
	// destaque: o primeiro item em alta com imagem de fundo e sinopse; senão, qualquer um
	for _, r := range home.Rows {
		for _, it := range r.Items {
			if it.Backdrop != nil && it.Overview != "" {
				home.Hero = it
				return home, nil
			}
		}
	}
	home.Hero = home.Rows[0].Items[0]
	return home, nil
}

// ---- busca ----------------------------------------------------------------------------------

// Search: typ = "all", "movie" ou "tv". Só títulos do catálogo, nunca torrents.
func (c *Client) Search(ctx context.Context, q, typ string) ([]Item, error) {
	q = strings.TrimSpace(q)
	key := "search|" + typ + "|" + strings.ToLower(q)
	return cached(c, key, ttlSearch, func() ([]Item, error) {
		path, itemType := "/search/multi", ""
		switch typ {
		case "movie":
			path, itemType = "/search/movie", "movie"
		case "tv":
			path, itemType = "/search/tv", "tv"
		}
		p := lang(langPrimary)
		p.Set("query", q)
		p.Set("include_adult", "false")
		p.Set("page", "1")
		var list rawList
		if err := c.get(ctx, path, p, &list); err != nil {
			return nil, err
		}
		return itemsOf(list, itemType, false), nil
	})
}

// ---- detalhe --------------------------------------------------------------------------------

type rawDetail struct {
	rawItem
	OriginalTitle  string `json:"original_title"`
	OriginalName   string `json:"original_name"`
	Runtime        int    `json:"runtime"`
	EpisodeRunTime []int  `json:"episode_run_time"`
	IMDbID         string `json:"imdb_id"`
	ExternalIDs    struct {
		IMDbID string `json:"imdb_id"`
	} `json:"external_ids"`
	Genres []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Credits struct {
		Cast []struct {
			Name      string `json:"name"`
			Character string `json:"character"`
		} `json:"cast"`
	} `json:"credits"`
	Seasons []struct {
		SeasonNumber int    `json:"season_number"`
		Name         string `json:"name"`
		EpisodeCount int    `json:"episode_count"`
	} `json:"seasons"`
}

// Detail devolve filme ou série (typ "movie" ou "tv").
func (c *Client) Detail(ctx context.Context, typ string, id int) (*Detail, error) {
	if typ != "movie" && typ != "tv" {
		return nil, ErrNotFound
	}
	key := fmt.Sprintf("detail|%s|%d", typ, id)
	return cached(c, key, ttlDetail, func() (*Detail, error) { return c.fetchDetail(ctx, typ, id) })
}

func (c *Client) fetchDetail(ctx context.Context, typ string, id int) (*Detail, error) {
	path := fmt.Sprintf("/%s/%d", typ, id)
	p := lang(langPrimary)
	if typ == "tv" {
		p.Set("append_to_response", "credits,external_ids")
	} else {
		p.Set("append_to_response", "credits")
	}
	var d rawDetail
	if err := c.get(ctx, path, p, &d); err != nil {
		return nil, err
	}
	base, ok := d.item(typ)
	if !ok {
		// título vazio em pt-BR: tenta o inglês antes de desistir
		d.Title, d.Name = d.OriginalTitle, d.OriginalName
		base, ok = d.item(typ)
	}
	// Fallback em inglês para o que o TMDB não traduziu (sinopse, título, imagens).
	if !ok || base.Overview == "" || base.Poster == nil || base.Backdrop == nil {
		var en rawDetail
		if err := c.get(ctx, path, lang(langFallback), &en); err == nil {
			if enItem, ok2 := en.item(typ); ok2 {
				if !ok {
					base, ok = enItem, true
				}
				if base.Overview == "" {
					base.Overview = enItem.Overview
				}
				if base.Poster == nil {
					base.Poster = enItem.Poster
				}
				if base.Backdrop == nil {
					base.Backdrop = enItem.Backdrop
				}
			}
		}
	}
	if !ok {
		return nil, ErrNotFound
	}

	det := &Detail{Item: base, Genres: []string{}, Cast: []CastMember{}}
	det.OriginalTitle = d.OriginalTitle
	if typ == "tv" {
		det.OriginalTitle = d.OriginalName
		det.IMDbID = d.ExternalIDs.IMDbID
		if len(d.EpisodeRunTime) > 0 && d.EpisodeRunTime[0] > 0 {
			m := d.EpisodeRunTime[0]
			det.RuntimeMin = &m
		}
		for _, s := range d.Seasons {
			if s.SeasonNumber < 1 { // especiais ignorados (decisão do plano, seção 11.4)
				continue
			}
			name := s.Name
			if name == "" {
				name = "Temporada " + strconv.Itoa(s.SeasonNumber)
			}
			det.Seasons = append(det.Seasons, SeasonSummary{Number: s.SeasonNumber, Name: name, EpisodeCount: s.EpisodeCount})
		}
	} else {
		det.IMDbID = d.IMDbID
		if d.Runtime > 0 {
			m := d.Runtime
			det.RuntimeMin = &m
		}
	}
	for _, g := range d.Genres {
		if g.Name != "" {
			det.Genres = append(det.Genres, g.Name)
		}
	}
	for i, m := range d.Credits.Cast {
		if i == 12 {
			break
		}
		det.Cast = append(det.Cast, CastMember{Name: m.Name, Character: m.Character})
	}
	return det, nil
}

// ---- temporada ------------------------------------------------------------------------------

type rawSeason struct {
	Name         string `json:"name"`
	SeasonNumber int    `json:"season_number"`
	Episodes     []struct {
		EpisodeNumber int     `json:"episode_number"`
		Name          string  `json:"name"`
		Overview      string  `json:"overview"`
		StillPath     *string `json:"still_path"`
		Runtime       int     `json:"runtime"`
		AirDate       string  `json:"air_date"`
	} `json:"episodes"`
}

func (c *Client) Season(ctx context.Context, tvID, n int) (*Season, error) {
	key := fmt.Sprintf("season|%d|%d", tvID, n)
	return cached(c, key, ttlSeason, func() (*Season, error) {
		path := fmt.Sprintf("/tv/%d/season/%d", tvID, n)
		var raw rawSeason
		if err := c.get(ctx, path, lang(langPrimary), &raw); err != nil {
			return nil, err
		}
		// Sinopses ou títulos sem tradução: completa com o inglês.
		missing := false
		for _, e := range raw.Episodes {
			if e.Overview == "" || e.Name == "" {
				missing = true
				break
			}
		}
		en := map[int][2]string{} // número -> {nome, sinopse}
		if missing {
			var rawEn rawSeason
			if err := c.get(ctx, path, lang(langFallback), &rawEn); err == nil {
				for _, e := range rawEn.Episodes {
					en[e.EpisodeNumber] = [2]string{e.Name, e.Overview}
				}
			}
		}
		out := &Season{Number: n, Name: raw.Name, Episodes: make([]Episode, 0, len(raw.Episodes))}
		if out.Name == "" {
			out.Name = "Temporada " + strconv.Itoa(n)
		}
		for _, e := range raw.Episodes {
			ep := Episode{Number: e.EpisodeNumber, Name: e.Name, Overview: e.Overview, Still: nonEmpty(e.StillPath)}
			if alt, ok := en[e.EpisodeNumber]; ok {
				if ep.Name == "" {
					ep.Name = alt[0]
				}
				if ep.Overview == "" {
					ep.Overview = alt[1]
				}
			}
			if ep.Name == "" {
				ep.Name = "Episódio " + strconv.Itoa(e.EpisodeNumber)
			}
			if e.Runtime > 0 {
				m := e.Runtime
				ep.RuntimeMin = &m
			}
			if e.AirDate != "" {
				d := e.AirDate
				ep.AirDate = &d
			}
			out.Episodes = append(out.Episodes, ep)
		}
		return out, nil
	})
}
