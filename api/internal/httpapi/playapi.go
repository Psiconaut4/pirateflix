package httpapi

import (
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"p4stream/api/internal/catalog"
	"p4stream/api/internal/db"
	"p4stream/api/internal/play"
	"p4stream/api/internal/streamurl"
)

var reSourceID = regexp.MustCompile(`^[0-9a-f]{24}$`)

const maxOffsetMs = 10 * 60 * 1000 // igual ao limite do streamer

// buildRef valida e monta a referência do título. Filme: temporada/episódio ignorados (0).
// Série: temporada >= 1 (especiais ignorados) e, se needEpisode, episódio >= 1.
func buildRef(typ string, id int, season, episode *int, needEpisode bool) (play.MediaRef, bool) {
	if !validType(typ) || id < 1 || id > maxTMDBID {
		return play.MediaRef{}, false
	}
	ref := play.MediaRef{Type: typ, ID: id}
	if typ == "tv" {
		if season == nil || *season < 1 || *season > 200 {
			return play.MediaRef{}, false
		}
		ref.Season = *season
		if episode != nil {
			if *episode < 0 || *episode > 5000 {
				return play.MediaRef{}, false
			}
			ref.Episode = *episode
		}
		if needEpisode && ref.Episode < 1 {
			return play.MediaRef{}, false
		}
	}
	return ref, true
}

func optInt(q url.Values, key string, min, max int) (*int, bool) {
	v := q.Get(key)
	if v == "" {
		return nil, true
	}
	n, ok := intParam(v, min, max)
	if !ok {
		return nil, false
	}
	return &n, true
}

// refFromQuery lê type, id, season e episode da query string.
func refFromQuery(w http.ResponseWriter, r *http.Request, needEpisode bool) (play.MediaRef, bool) {
	q := r.URL.Query()
	id, okID := intParam(q.Get("id"), 1, maxTMDBID)
	season, ok1 := optInt(q, "season", 0, 200)
	episode, ok2 := optInt(q, "episode", 0, 5000)
	if !okID || !ok1 || !ok2 {
		badRequest(w, "Título inválido.")
		return play.MediaRef{}, false
	}
	ref, ok := buildRef(q.Get("type"), id, season, episode, needEpisode)
	if !ok {
		badRequest(w, "Informe o título, a temporada e o episódio corretamente.")
		return play.MediaRef{}, false
	}
	return ref, true
}

// GET /api/play/versions?type=&id=&season=&episode=
func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request, p *principal) {
	ref, ok := refFromQuery(w, r, false)
	if !ok {
		return
	}
	res, err := s.play.Versions(r.Context(), p.profile().ID, p.profile().Prefs, ref)
	switch {
	case errors.Is(err, play.ErrSearchDown):
		writeError(w, http.StatusServiceUnavailable, "search_down", "A busca de versões está fora do ar agora. Tente de novo em instantes.")
	case isCatalogError(err):
		s.catalogError(w, err)
	case err != nil:
		s.internalError(w, "versões", err)
	default:
		writeJSON(w, http.StatusOK, res)
	}
}

func isCatalogError(err error) bool {
	return errors.Is(err, catalog.ErrNotFound) || errors.Is(err, catalog.ErrNotConfigured) ||
		errors.Is(err, catalog.ErrUnavailable)
}

type chosenBody struct {
	Type     string `json:"type"`
	ID       int    `json:"id"`
	Season   *int   `json:"season"`
	SourceID string `json:"source_id"`
}

// PUT /api/play/chosen  -> vale para o filme ou para a TEMPORADA inteira
func (s *Server) handleChosenPut(w http.ResponseWriter, r *http.Request, p *principal) {
	var b chosenBody
	if !decodeJSON(w, r, &b) {
		return
	}
	ref, ok := buildRef(b.Type, b.ID, b.Season, nil, false)
	if !ok || !reSourceID.MatchString(b.SourceID) {
		badRequest(w, "Pedido inválido.")
		return
	}
	err := s.play.SetChosen(r.Context(), p.profile().ID, p.profile().Prefs, ref, b.SourceID)
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, "version_gone", "Essa versão não está mais disponível. Atualize a lista de versões.")
	case isCatalogError(err):
		s.catalogError(w, err)
	case err != nil:
		s.internalError(w, "escolher versão", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// DELETE /api/play/chosen?type=&id=&season=  -> volta ao automático
func (s *Server) handleChosenDelete(w http.ResponseWriter, r *http.Request, p *principal) {
	q := r.URL.Query()
	id, okID := intParam(q.Get("id"), 1, maxTMDBID)
	season, okS := optInt(q, "season", 0, 200)
	if !okID || !okS {
		badRequest(w, "Pedido inválido.")
		return
	}
	ref, ok := buildRef(q.Get("type"), id, season, nil, false)
	if !ok {
		badRequest(w, "Pedido inválido.")
		return
	}
	season0 := 0
	if ref.Type == "tv" {
		season0 = ref.Season
	}
	if err := s.store.DeleteChosen(r.Context(), p.profile().ID, ref.Type, ref.ID, season0); err != nil {
		s.internalError(w, "voltar ao automático", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type playBody struct {
	Type           string `json:"type"`
	ID             int    `json:"id"`
	Season         *int   `json:"season"`
	Episode        *int   `json:"episode"`
	SourceID       string `json:"source_id"`
	ConfirmSuspect bool   `json:"confirm_suspect"`
}

// POST /api/play  -> 202 {play_id}
func (s *Server) handlePlayStart(w http.ResponseWriter, r *http.Request, p *principal) {
	var b playBody
	if !decodeJSON(w, r, &b) {
		return
	}
	ref, ok := buildRef(b.Type, b.ID, b.Season, b.Episode, true)
	if !ok {
		badRequest(w, "Informe o título, a temporada e o episódio corretamente.")
		return
	}
	if b.SourceID != "" && !reSourceID.MatchString(b.SourceID) {
		badRequest(w, "Versão inválida.")
		return
	}
	id := s.play.Start(p.profile().ID, p.profile().Prefs, play.Request{
		Ref: ref, SourceID: b.SourceID, ConfirmSuspect: b.ConfirmSuspect,
	})
	writeJSON(w, http.StatusAccepted, map[string]string{"play_id": id})
}

// GET /api/play/{play_id}
func (s *Server) handlePlayStatus(w http.ResponseWriter, r *http.Request, p *principal) {
	st, err := s.play.Status(r.Context(), r.PathValue("play_id"), p.profile().ID)
	if errors.Is(err, play.ErrJobNotFound) {
		writeError(w, http.StatusNotFound, "not_found", "Essa reprodução não existe mais. Comece de novo.")
		return
	}
	if err != nil {
		s.internalError(w, "estado da reprodução", err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// POST /api/play/{play_id}/subtitles/{track_id}/prepare  -> 202
func (s *Server) handlePrepareSubtitle(w http.ResponseWriter, r *http.Request, p *principal) {
	err := s.play.PrepareSubtitle(r.Context(), r.PathValue("play_id"), p.profile().ID, r.PathValue("track_id"))
	switch {
	case err == nil:
		w.WriteHeader(http.StatusAccepted)
	case errors.Is(err, play.ErrJobNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Essa reprodução não existe mais. Comece de novo.")
	case errors.Is(err, play.ErrTrackNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Legenda não encontrada.")
	case errors.Is(err, play.ErrNotReady):
		writeError(w, http.StatusConflict, "not_ready", "A reprodução ainda não está pronta.")
	case errors.Is(err, play.ErrSubtitleUnavailable):
		writeError(w, http.StatusConflict, "subtitle_busy", "A legenda ainda não pode ser preparada. Tente de novo em instantes.")
	default:
		s.log.Warn("preparar legenda", "erro", err.Error())
		writeError(w, http.StatusBadGateway, "subtitle_failed", "Não foi possível preparar a legenda agora.")
	}
}

// GET /api/xsubs/{play_id}?track=..&exp=..&sig=..[&offset_ms=N]  -> WebVTT (legenda online).
// Sem autenticação por sessão: o <track> do navegador/TV não envia cabeçalho; vale a URL assinada
// (a api só a entrega na resposta de GET /api/play/{play_id}, que é autenticada).
func (s *Server) handleExternalSubtitle(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	exp, err := strconv.ParseInt(q.Get("exp"), 10, 64)
	off := 0
	if v := q.Get("offset_ms"); v != "" {
		off, _ = strconv.Atoi(v)
	}
	if err != nil || off < -maxOffsetMs || off > maxOffsetMs {
		writeError(w, http.StatusBadRequest, "bad_request", "Link de legenda inválido.")
		return
	}
	vtt, err := s.play.ExternalSubtitle(r.Context(), r.PathValue("play_id"), q.Get("track"), exp, q.Get("sig"), off)
	switch {
	case err == nil:
		w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(vtt)
	case errors.Is(err, streamurl.ErrInvalid):
		writeError(w, http.StatusForbidden, "forbidden", "Link de legenda inválido ou expirado.")
	case errors.Is(err, play.ErrJobNotFound), errors.Is(err, play.ErrTrackNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Legenda não encontrada.")
	case errors.Is(err, play.ErrNotReady):
		writeError(w, http.StatusConflict, "not_ready", "A reprodução ainda não está pronta.")
	default:
		writeError(w, http.StatusBadGateway, "subtitle_failed", "Não foi possível obter a legenda agora.")
	}
}

// DELETE /api/play/{play_id}  -> 204 (idempotente)
func (s *Server) handlePlayCancel(w http.ResponseWriter, r *http.Request, p *principal) {
	s.play.Cancel(r.PathValue("play_id"), p.profile().ID)
	w.WriteHeader(http.StatusNoContent)
}

// ---- sincronia da legenda -------------------------------------------------------------------

func offsetKey(ref play.MediaRef) (season, episode int) {
	if ref.Type == "tv" {
		return ref.Season, ref.Episode
	}
	return 0, 0
}

// GET /api/play/subtitle-offset?type=&id=&season=&episode=
func (s *Server) handleOffsetGet(w http.ResponseWriter, r *http.Request, p *principal) {
	ref, ok := refFromQuery(w, r, true)
	if !ok {
		return
	}
	season, episode := offsetKey(ref)
	ms, err := s.store.GetOffset(r.Context(), p.profile().ID, ref.Type, ref.ID, season, episode)
	if err != nil {
		s.internalError(w, "sincronia da legenda", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"offset_ms": ms})
}

// PUT /api/play/subtitle-offset?type=&id=&season=&episode=   {"offset_ms": N}
func (s *Server) handleOffsetPut(w http.ResponseWriter, r *http.Request, p *principal) {
	ref, ok := refFromQuery(w, r, true)
	if !ok {
		return
	}
	var b struct {
		OffsetMs *int `json:"offset_ms"`
	}
	if !decodeJSON(w, r, &b) {
		return
	}
	if b.OffsetMs == nil || *b.OffsetMs < -maxOffsetMs || *b.OffsetMs > maxOffsetMs {
		badRequest(w, "Ajuste de legenda inválido (no máximo 10 minutos para cada lado).")
		return
	}
	season, episode := offsetKey(ref)
	if err := s.store.SetOffset(r.Context(), p.profile().ID, ref.Type, ref.ID, season, episode, *b.OffsetMs); err != nil {
		s.internalError(w, "salvar sincronia da legenda", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"offset_ms": *b.OffsetMs})
}
