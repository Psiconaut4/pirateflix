package httpapi

import (
	"errors"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"p4stream/api/internal/catalog"
	"p4stream/api/internal/db"
)

// ---- catálogo -------------------------------------------------------------------------------

// catalogError traduz erros do catálogo em respostas humanas (o detalhe fica só no log).
func (s *Server) catalogError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, catalog.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Título não encontrado.")
	case errors.Is(err, catalog.ErrNotConfigured):
		writeError(w, http.StatusServiceUnavailable, "catalog_not_configured",
			"O catálogo ainda não foi configurado pelo administrador.")
	default:
		s.log.Warn("catálogo indisponível", "erro", err.Error())
		writeError(w, http.StatusBadGateway, "catalog_unavailable",
			"Não foi possível carregar o catálogo agora. Tente de novo em instantes.")
	}
}

// GET /api/catalog/home
func (s *Server) handleHome(w http.ResponseWriter, r *http.Request, _ *principal) {
	home, err := s.cat.Home(r.Context())
	if err != nil {
		s.catalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, home)
}

// GET /api/catalog/search?q=&type=all|movie|tv
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request, _ *principal) {
	q := r.URL.Query().Get("q")
	typ := r.URL.Query().Get("type")
	if typ == "" {
		typ = "all"
	}
	if !oneOf(typ, "all", "movie", "tv") {
		badRequest(w, "Tipo inválido.")
		return
	}
	if utf8.RuneCountInString(q) > 100 {
		badRequest(w, "A busca é longa demais.")
		return
	}
	if strings.TrimSpace(q) == "" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []catalog.Item{}})
		return
	}
	items, err := s.cat.Search(r.Context(), q, typ)
	if err != nil {
		s.catalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nonNilItems(items)})
}

// GET /api/catalog/{movie|tv}/{id}
func (s *Server) handleDetail(w http.ResponseWriter, r *http.Request, _ *principal) {
	typ := r.PathValue("type")
	id, ok := intParam(r.PathValue("id"), 1, maxTMDBID)
	if !validType(typ) || !ok {
		badRequest(w, "Título inválido.")
		return
	}
	d, err := s.cat.Detail(r.Context(), typ, id)
	if err != nil {
		s.catalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// GET /api/catalog/tv/{id}/season/{n}
func (s *Server) handleSeason(w http.ResponseWriter, r *http.Request, _ *principal) {
	id, ok1 := intParam(r.PathValue("id"), 1, maxTMDBID)
	n, ok2 := intParam(r.PathValue("n"), 0, 200)
	if !ok1 || !ok2 {
		badRequest(w, "Temporada inválida.")
		return
	}
	season, err := s.cat.Season(r.Context(), id, n)
	if err != nil {
		s.catalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, season)
}

func nonNilItems(in []catalog.Item) []catalog.Item {
	if in == nil {
		return []catalog.Item{}
	}
	return in
}

// ---- itens de um perfil (lista e progresso) ---------------------------------------------------

type titleKey struct {
	Type string
	ID   int
}

// loadItems busca em paralelo (e com cache) os metadados de vários títulos, preservando a ordem.
// Título que o catálogo não devolve é omitido, em vez de derrubar a lista toda.
func (s *Server) loadItems(r *http.Request, keys []titleKey) []*catalog.Detail {
	out := make([]*catalog.Detail, len(keys))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, k := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if d, err := s.cat.Detail(r.Context(), k.Type, k.ID); err == nil {
				out[i] = d
			}
		}()
	}
	wg.Wait()
	return out
}

// GET /api/list
func (s *Server) handleListGet(w http.ResponseWriter, r *http.Request, p *principal) {
	entries, err := s.store.ListMy(r.Context(), p.profile().ID)
	if err != nil {
		s.internalError(w, "minha lista", err)
		return
	}
	keys := make([]titleKey, len(entries))
	for i, e := range entries {
		keys[i] = titleKey{e.Type, e.TMDBID}
	}
	items := []catalog.Item{}
	for _, d := range s.loadItems(r, keys) {
		if d != nil {
			items = append(items, d.Item)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func listParams(w http.ResponseWriter, r *http.Request) (string, int, bool) {
	typ := r.PathValue("type")
	id, ok := intParam(r.PathValue("id"), 1, maxTMDBID)
	if !validType(typ) || !ok {
		badRequest(w, "Título inválido.")
		return "", 0, false
	}
	return typ, id, true
}

// PUT /api/list/{movie|tv}/{id}
func (s *Server) handleListPut(w http.ResponseWriter, r *http.Request, p *principal) {
	typ, id, ok := listParams(w, r)
	if !ok {
		return
	}
	// só entra na lista o que existe no catálogo (evita lixo no banco)
	if _, err := s.cat.Detail(r.Context(), typ, id); err != nil {
		s.catalogError(w, err)
		return
	}
	if err := s.store.AddToList(r.Context(), p.profile().ID, typ, id); err != nil {
		s.internalError(w, "adicionar à lista", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/list/{movie|tv}/{id}
func (s *Server) handleListDelete(w http.ResponseWriter, r *http.Request, p *principal) {
	typ, id, ok := listParams(w, r)
	if !ok {
		return
	}
	if err := s.store.RemoveFromList(r.Context(), p.profile().ID, typ, id); err != nil {
		s.internalError(w, "remover da lista", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- progresso ------------------------------------------------------------------------------

// completedThreshold: a partir de 90% da duração o título conta como concluído (plano, 11.4).
const completedThreshold = 0.9

// isCompleted é pura (testada).
func isCompleted(position, duration int) bool {
	return duration > 0 && float64(position)/float64(duration) >= completedThreshold
}

type progressBody struct {
	ID          int      `json:"id"`
	Type        string   `json:"type"`
	Season      *int     `json:"season"`
	Episode     *int     `json:"episode"`
	PositionSec *float64 `json:"position_sec"`
	DurationSec *float64 `json:"duration_sec"`
}

const maxSeconds = 7 * 24 * 3600

func secondsOf(v *float64) (int, bool) {
	if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) || *v < 0 || *v > maxSeconds {
		return 0, false
	}
	return int(math.Round(*v)), true
}

// PUT /api/progress
func (s *Server) handleProgressPut(w http.ResponseWriter, r *http.Request, p *principal) {
	var b progressBody
	if !decodeJSON(w, r, &b) {
		return
	}
	pos, ok1 := secondsOf(b.PositionSec)
	dur, ok2 := secondsOf(b.DurationSec)
	if !validType(b.Type) || b.ID < 1 || b.ID > maxTMDBID || !ok1 || !ok2 {
		badRequest(w, "Dados de progresso inválidos.")
		return
	}
	season, episode := 0, 0
	if b.Type == "tv" {
		if b.Season == nil || b.Episode == nil || *b.Season < 0 || *b.Season > 200 || *b.Episode < 0 || *b.Episode > 5000 {
			badRequest(w, "Informe a temporada e o episódio.")
			return
		}
		season, episode = *b.Season, *b.Episode
	}
	err := s.store.UpsertProgress(r.Context(), p.profile().ID, db.Progress{
		Type: b.Type, TMDBID: b.ID, Season: season, Episode: episode,
		PositionSec: pos, DurationSec: dur, Completed: isCompleted(pos, dur),
	})
	if err != nil {
		s.internalError(w, "salvar progresso", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// nextEpisode devolve o episódio seguinte usando as temporadas do catálogo (especiais ignorados):
// o próximo da mesma temporada ou o primeiro da próxima. false = a série acabou. Pura (testada).
func nextEpisode(seasons []catalog.SeasonSummary, season, episode int) (int, int, bool) {
	for _, s := range seasons {
		if s.Number == season && episode < s.EpisodeCount {
			return season, episode + 1, true
		}
	}
	next, found := 0, false
	for _, s := range seasons {
		if s.Number > season && s.EpisodeCount > 0 && (!found || s.Number < next) {
			next, found = s.Number, true
		}
	}
	if found {
		return next, 1, true
	}
	return 0, 0, false
}

type continueEntry struct {
	Item        catalog.Item `json:"item"`
	Season      *int         `json:"season,omitempty"`
	Episode     *int         `json:"episode,omitempty"`
	EpisodeName *string      `json:"episode_name,omitempty"`
	PositionSec int          `json:"position_sec"`
	DurationSec int          `json:"duration_sec"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

const maxContinue = 20

// GET /api/progress/continue
func (s *Server) handleContinue(w http.ResponseWriter, r *http.Request, p *principal) {
	rows, err := s.store.RecentProgress(r.Context(), p.profile().ID, 300)
	if err != nil {
		s.internalError(w, "continuar assistindo", err)
		return
	}
	// uma linha por título: a mais recente
	seen := map[titleKey]bool{}
	var latest []db.Progress
	for _, row := range rows {
		k := titleKey{row.Type, row.TMDBID}
		if seen[k] {
			continue
		}
		seen[k] = true
		latest = append(latest, row)
		if len(latest) == maxContinue {
			break
		}
	}

	entries := make([]*continueEntry, len(latest))
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for i, row := range latest {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			entries[i] = s.continueEntryFor(r, row)
		}()
	}
	wg.Wait()

	out := make([]*continueEntry, 0, len(entries))
	for _, e := range entries {
		if e != nil {
			out = append(out, e)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

// continueEntryFor monta o item da fileira "Continuar assistindo" (nil = não entra).
func (s *Server) continueEntryFor(r *http.Request, row db.Progress) *continueEntry {
	d, err := s.cat.Detail(r.Context(), row.Type, row.TMDBID)
	if err != nil {
		return nil
	}
	e := &continueEntry{Item: d.Item, PositionSec: row.PositionSec, DurationSec: row.DurationSec, UpdatedAt: row.UpdatedAt}
	if row.Type == "movie" {
		if row.Completed {
			return nil // filme concluído sai da lista
		}
		return e
	}
	season, episode := row.Season, row.Episode
	if row.Completed {
		ns, ne, ok := nextEpisode(d.Seasons, season, episode)
		if !ok {
			return nil // série terminada
		}
		season, episode = ns, ne
		e.PositionSec, e.DurationSec = 0, 0
	}
	e.Season, e.Episode = &season, &episode
	if sn, err := s.cat.Season(r.Context(), row.TMDBID, season); err == nil {
		for _, ep := range sn.Episodes {
			if ep.Number == episode {
				name := ep.Name
				e.EpisodeName = &name
				break
			}
		}
	}
	return e
}

type progressEntryView struct {
	Season      int  `json:"season"`
	Episode     int  `json:"episode"`
	PositionSec int  `json:"position_sec"`
	DurationSec int  `json:"duration_sec"`
	Completed   bool `json:"completed"`
}

// GET /api/progress/{movie|tv}/{id}
func (s *Server) handleProgressTitle(w http.ResponseWriter, r *http.Request, p *principal) {
	typ, id, ok := listParams(w, r)
	if !ok {
		return
	}
	rows, err := s.store.TitleProgress(r.Context(), p.profile().ID, typ, id)
	if err != nil {
		s.internalError(w, "progresso do título", err)
		return
	}
	entries := make([]progressEntryView, 0, len(rows))
	for _, row := range rows {
		entries = append(entries, progressEntryView{row.Season, row.Episode, row.PositionSec, row.DurationSec, row.Completed})
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

// DELETE /api/progress
func (s *Server) handleProgressClear(w http.ResponseWriter, r *http.Request, p *principal) {
	if err := s.store.ClearProgress(r.Context(), p.profile().ID); err != nil {
		s.internalError(w, "limpar histórico", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/progress/{movie|tv}/{id}
func (s *Server) handleProgressClearTitle(w http.ResponseWriter, r *http.Request, p *principal) {
	typ, id, ok := listParams(w, r)
	if !ok {
		return
	}
	if err := s.store.ClearTitleProgress(r.Context(), p.profile().ID, typ, id); err != nil {
		s.internalError(w, "limpar título do histórico", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
