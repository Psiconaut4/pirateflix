package httpapi

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"p4stream/api/internal/auth"
	"p4stream/api/internal/db"
)

// ---- validação (funções puras, testadas em httpapi_test.go) ----------------------------------

var reUsername = regexp.MustCompile(`^[\p{L}\p{N}._ -]+$`)

const (
	minPasswordLen = 8
	maxPasswordLen = 128
)

func validUsername(u string) bool {
	n := utf8.RuneCountInString(u)
	return n >= 3 && n <= 32 && reUsername.MatchString(u) && u == strings.TrimSpace(u)
}

func validPassword(p string) bool {
	n := utf8.RuneCountInString(p)
	return n >= minPasswordLen && n <= maxPasswordLen
}

// prefsPatch: atualização parcial das preferências (campos ausentes não mudam).
type prefsPatch struct {
	AudioLang    *string `json:"audio_lang"`
	SubtitleLang *string `json:"subtitle_lang"`
	AutoSubtitle *bool   `json:"auto_subtitle"`
	SubtitleSize *string `json:"subtitle_size"`
	Quality      *string `json:"quality"`
}

func oneOf(s string, opts ...string) bool {
	for _, o := range opts {
		if s == o {
			return true
		}
	}
	return false
}

// applyPrefs aplica o patch sobre as preferências atuais, validando cada valor.
func applyPrefs(cur db.Prefs, p prefsPatch) (db.Prefs, error) {
	if p.AudioLang != nil {
		if !oneOf(*p.AudioLang, "pt-br", "en") {
			return cur, errors.New("Idioma de áudio inválido.")
		}
		cur.AudioLang = *p.AudioLang
	}
	if p.SubtitleLang != nil {
		if !oneOf(*p.SubtitleLang, "pt-br", "en") {
			return cur, errors.New("Idioma de legenda inválido.")
		}
		cur.SubtitleLang = *p.SubtitleLang
	}
	if p.AutoSubtitle != nil {
		cur.AutoSubtitle = *p.AutoSubtitle
	}
	if p.SubtitleSize != nil {
		if !oneOf(*p.SubtitleSize, "small", "medium", "large") {
			return cur, errors.New("Tamanho de legenda inválido.")
		}
		cur.SubtitleSize = *p.SubtitleSize
	}
	if p.Quality != nil {
		if !oneOf(*p.Quality, "auto", "light", "best") {
			return cur, errors.New("Qualidade inválida.")
		}
		cur.Quality = *p.Quality
	}
	return cur, nil
}

func cleanDeviceName(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	if s == "" {
		s = "Aparelho"
	}
	return s
}

// ---- login e conta --------------------------------------------------------------------------

type loginRequest struct {
	Username   string `json:"username"`
	Password   string `json:"password"`
	DeviceName string `json:"device_name"`
}

func writeTooMany(w http.ResponseWriter, wait time.Duration) {
	secs := int(wait.Seconds()) + 1
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	writeJSON(w, http.StatusTooManyRequests, errorBody{
		Error:         "too_many_attempts",
		Message:       "Muitas tentativas. Aguarde um pouco e tente de novo.",
		RetryAfterSec: secs,
	})
}

// POST /api/auth/login
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	username := strings.TrimSpace(req.Username)
	ukey := strings.ToLower(username)
	if r := []rune(ukey); len(r) > 64 { // a chave do limitador não pode crescer sem limite
		ukey = string(r[:64])
	}
	ipKey := "ip:" + clientIP(r, s.cfg.TrustedProxyHops)
	userKey := "u:" + ukey

	if wait := max(s.limitIP.Check(ipKey), s.limitUser.Check(userKey)); wait > 0 {
		writeTooMany(w, wait)
		return
	}

	fail := func() {
		s.limitIP.Fail(ipKey)
		s.limitUser.Fail(userKey)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "Usuário ou senha incorretos.")
	}
	if username == "" || req.Password == "" || len(req.Password) > 1024 {
		auth.BurnPasswordTime(req.Password)
		fail()
		return
	}
	profile, hash, err := s.store.ProfileByUsername(r.Context(), username)
	switch {
	case errors.Is(err, db.ErrNotFound):
		auth.BurnPasswordTime(req.Password) // mesmo custo de tempo de um usuário que existe
		fail()
		return
	case err != nil:
		s.internalError(w, "login", err)
		return
	}
	if !auth.CheckPassword(hash, req.Password) {
		fail()
		return
	}
	s.limitUser.Success(userKey) // o do IP só zera sozinho com o tempo

	token, tokenHash, err := auth.NewToken()
	if err != nil {
		s.internalError(w, "token", err)
		return
	}
	if _, err := s.store.CreateSession(r.Context(), profile.ID, tokenHash, cleanDeviceName(req.DeviceName)); err != nil {
		s.internalError(w, "criar sessão", err)
		return
	}
	s.setCookie(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "profile": profile})
}

// POST /api/auth/logout
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, p *principal) {
	if _, err := s.store.RevokeSession(r.Context(), p.Session.ID); err != nil {
		s.internalError(w, "logout", err)
		return
	}
	s.clearCookie(w, r)
	w.WriteHeader(http.StatusNoContent)
}

// GET /api/me
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, p *principal) {
	writeJSON(w, http.StatusOK, map[string]any{
		"profile": p.profile(),
		"session": map[string]any{"id": p.Session.ID, "device_name": p.Session.DeviceName},
	})
}

// PATCH /api/me  {"prefs": {...parcial}}
func (s *Server) handlePatchMe(w http.ResponseWriter, r *http.Request, p *principal) {
	var body struct {
		Prefs prefsPatch `json:"prefs"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	next, err := applyPrefs(p.profile().Prefs, body.Prefs)
	if err != nil {
		badRequest(w, err.Error())
		return
	}
	if err := s.store.UpdatePrefs(r.Context(), p.profile().ID, next); err != nil {
		s.internalError(w, "preferências", err)
		return
	}
	prof := p.profile()
	prof.Prefs = next
	writeJSON(w, http.StatusOK, prof)
}

// PUT /api/me/password  {"current": "...", "new": "..."}  -> derruba as OUTRAS sessões do perfil
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, p *principal) {
	var body struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !validPassword(body.New) {
		badRequest(w, "A nova senha deve ter entre 8 e 128 caracteres.")
		return
	}
	userKey := "u:" + strings.ToLower(p.profile().Username)
	if wait := s.limitUser.Check(userKey); wait > 0 {
		writeTooMany(w, wait)
		return
	}
	hash, err := s.store.ProfilePasswordHash(r.Context(), p.profile().ID)
	if err != nil {
		s.internalError(w, "senha", err)
		return
	}
	if len(body.Current) > 1024 || !auth.CheckPassword(hash, body.Current) {
		s.limitUser.Fail(userKey)
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "A senha atual está incorreta.")
		return
	}
	s.limitUser.Success(userKey)
	newHash, err := auth.HashPassword(body.New)
	if err != nil {
		s.internalError(w, "hash da senha", err)
		return
	}
	if err := s.store.SetPassword(r.Context(), p.profile().ID, newHash); err != nil {
		s.internalError(w, "trocar senha", err)
		return
	}
	if err := s.store.RevokeProfileSessions(r.Context(), p.profile().ID, p.Session.ID); err != nil {
		s.internalError(w, "derrubar sessões", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- administração --------------------------------------------------------------------------

func pathID(r *http.Request, name string) (int64, bool) {
	n, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	return n, err == nil && n >= 1
}

// GET /api/admin/profiles
func (s *Server) handleAdminProfiles(w http.ResponseWriter, r *http.Request, _ *principal) {
	list, err := s.store.ListAdminProfiles(r.Context())
	if err != nil {
		s.internalError(w, "listar perfis", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// POST /api/admin/profiles  {"username","password","is_admin"?}
func (s *Server) handleAdminCreateProfile(w http.ResponseWriter, r *http.Request, _ *principal) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		IsAdmin  bool   `json:"is_admin"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	body.Username = strings.TrimSpace(body.Username)
	if !validUsername(body.Username) {
		badRequest(w, "O nome de usuário deve ter de 3 a 32 caracteres (letras, números, espaço, ponto, hífen ou sublinhado).")
		return
	}
	if !validPassword(body.Password) {
		badRequest(w, "A senha deve ter entre 8 e 128 caracteres.")
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		s.internalError(w, "hash da senha", err)
		return
	}
	prof, err := s.store.CreateProfile(r.Context(), body.Username, hash, body.IsAdmin)
	if errors.Is(err, db.ErrUsernameTaken) {
		writeError(w, http.StatusConflict, "username_taken", "Já existe um perfil com esse nome.")
		return
	}
	if err != nil {
		s.internalError(w, "criar perfil", err)
		return
	}
	writeJSON(w, http.StatusCreated, prof)
}

// DELETE /api/admin/profiles/{id}
func (s *Server) handleAdminDeleteProfile(w http.ResponseWriter, r *http.Request, p *principal) {
	id, ok := pathID(r, "id")
	if !ok {
		badRequest(w, "Perfil inválido.")
		return
	}
	if id == p.profile().ID {
		writeError(w, http.StatusConflict, "cannot_delete_self", "Você não pode excluir o seu próprio perfil.")
		return
	}
	err := s.store.DeleteProfile(r.Context(), id)
	switch {
	case errors.Is(err, db.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "Perfil não encontrado.")
	case errors.Is(err, db.ErrLastAdmin):
		writeError(w, http.StatusConflict, "last_admin", "Não é possível excluir o último administrador.")
	case err != nil:
		s.internalError(w, "excluir perfil", err)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// PUT /api/admin/profiles/{id}/password  {"password"}  -> derruba as sessões do perfil
func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request, _ *principal) {
	id, ok := pathID(r, "id")
	if !ok {
		badRequest(w, "Perfil inválido.")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &body) {
		return
	}
	if !validPassword(body.Password) {
		badRequest(w, "A senha deve ter entre 8 e 128 caracteres.")
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		s.internalError(w, "hash da senha", err)
		return
	}
	if err := s.store.SetPassword(r.Context(), id, hash); err != nil {
		if errors.Is(err, db.ErrNotFound) {
			writeError(w, http.StatusNotFound, "not_found", "Perfil não encontrado.")
			return
		}
		s.internalError(w, "redefinir senha", err)
		return
	}
	if err := s.store.RevokeProfileSessions(r.Context(), id, 0); err != nil {
		s.internalError(w, "derrubar sessões", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DELETE /api/admin/profiles/{id}/sessions  -> derruba todos os aparelhos do perfil
func (s *Server) handleAdminRevokeProfileSessions(w http.ResponseWriter, r *http.Request, _ *principal) {
	id, ok := pathID(r, "id")
	if !ok {
		badRequest(w, "Perfil inválido.")
		return
	}
	if err := s.store.RevokeProfileSessions(r.Context(), id, 0); err != nil {
		s.internalError(w, "derrubar sessões", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type adminSessionView struct {
	db.AdminSession
	Current bool `json:"current"`
}

// GET /api/admin/sessions
func (s *Server) handleAdminSessions(w http.ResponseWriter, r *http.Request, p *principal) {
	list, err := s.store.ListSessions(r.Context())
	if err != nil {
		s.internalError(w, "listar sessões", err)
		return
	}
	out := make([]adminSessionView, 0, len(list))
	for _, a := range list {
		out = append(out, adminSessionView{AdminSession: a, Current: a.ID == p.Session.ID})
	}
	writeJSON(w, http.StatusOK, out)
}

// DELETE /api/admin/sessions/{id}
func (s *Server) handleAdminRevokeSession(w http.ResponseWriter, r *http.Request, _ *principal) {
	id, ok := pathID(r, "id")
	if !ok {
		badRequest(w, "Aparelho inválido.")
		return
	}
	done, err := s.store.RevokeSession(r.Context(), id)
	if err != nil {
		s.internalError(w, "derrubar sessão", err)
		return
	}
	if !done {
		writeError(w, http.StatusNotFound, "not_found", "Aparelho não encontrado.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
