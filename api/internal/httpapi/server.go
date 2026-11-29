// Package httpapi implementa o contrato HTTP da api (plan.md, seção 12.2): rotas, autenticação
// por sessão, validação de entrada e respostas de erro em português, sem detalhes internos.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"p4stream/api/internal/auth"
	"p4stream/api/internal/catalog"
	"p4stream/api/internal/config"
	"p4stream/api/internal/db"
	"p4stream/api/internal/play"
)

const (
	cookieName   = "pf_session"
	maxBodyBytes = 64 << 10 // limite do corpo de qualquer requisição JSON
)

type Server struct {
	cfg      config.Config
	store    *db.Store
	cat      *catalog.Client
	play     *play.Service
	streamer *play.StreamerClient
	log      *slog.Logger

	// Limite de tentativas de login, com espera crescente. Por IP é mais folgado (várias pessoas
	// podem sair pelo mesmo IP de casa); por usuário é mais apertado.
	limitIP   *auth.Limiter
	limitUser *auth.Limiter
}

func New(cfg config.Config, store *db.Store, cat *catalog.Client, svc *play.Service, st *play.StreamerClient, log *slog.Logger) *Server {
	return &Server{
		cfg: cfg, store: store, cat: cat, play: svc, streamer: st, log: log,
		limitIP:   auth.NewLimiter(20, 2*time.Second, 15*time.Minute, 30*time.Minute),
		limitUser: auth.NewLimiter(5, 2*time.Second, 15*time.Minute, 30*time.Minute),
	}
}

// Handler monta as rotas e os middlewares (recuperação de pânico, log, cabeçalhos).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})

	// autenticação e conta
	mux.HandleFunc("POST /api/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/auth/logout", s.authed(s.handleLogout))
	mux.HandleFunc("GET /api/me", s.authed(s.handleMe))
	mux.HandleFunc("PATCH /api/me", s.authed(s.handlePatchMe))
	mux.HandleFunc("PUT /api/me/password", s.authed(s.handleChangePassword))

	// administração
	mux.HandleFunc("GET /api/admin/profiles", s.admin(s.handleAdminProfiles))
	mux.HandleFunc("POST /api/admin/profiles", s.admin(s.handleAdminCreateProfile))
	mux.HandleFunc("DELETE /api/admin/profiles/{id}", s.admin(s.handleAdminDeleteProfile))
	mux.HandleFunc("PUT /api/admin/profiles/{id}/password", s.admin(s.handleAdminResetPassword))
	mux.HandleFunc("DELETE /api/admin/profiles/{id}/sessions", s.admin(s.handleAdminRevokeProfileSessions))
	mux.HandleFunc("GET /api/admin/sessions", s.admin(s.handleAdminSessions))
	mux.HandleFunc("DELETE /api/admin/sessions/{id}", s.admin(s.handleAdminRevokeSession))

	// catálogo
	mux.HandleFunc("GET /api/catalog/home", s.authed(s.handleHome))
	mux.HandleFunc("GET /api/catalog/search", s.authed(s.handleSearch))
	mux.HandleFunc("GET /api/catalog/{type}/{id}", s.authed(s.handleDetail))
	mux.HandleFunc("GET /api/catalog/tv/{id}/season/{n}", s.authed(s.handleSeason))

	// minha lista e progresso
	mux.HandleFunc("GET /api/list", s.authed(s.handleListGet))
	mux.HandleFunc("PUT /api/list/{type}/{id}", s.authed(s.handleListPut))
	mux.HandleFunc("DELETE /api/list/{type}/{id}", s.authed(s.handleListDelete))
	mux.HandleFunc("PUT /api/progress", s.authed(s.handleProgressPut))
	mux.HandleFunc("GET /api/progress/continue", s.authed(s.handleContinue))
	mux.HandleFunc("GET /api/progress/{type}/{id}", s.authed(s.handleProgressTitle))
	mux.HandleFunc("DELETE /api/progress", s.authed(s.handleProgressClear))
	mux.HandleFunc("DELETE /api/progress/{type}/{id}", s.authed(s.handleProgressClearTitle))

	// versões e reprodução
	mux.HandleFunc("GET /api/play/versions", s.authed(s.handleVersions))
	mux.HandleFunc("PUT /api/play/chosen", s.authed(s.handleChosenPut))
	mux.HandleFunc("DELETE /api/play/chosen", s.authed(s.handleChosenDelete))
	mux.HandleFunc("GET /api/play/subtitle-offset", s.authed(s.handleOffsetGet))
	mux.HandleFunc("PUT /api/play/subtitle-offset", s.authed(s.handleOffsetPut))
	mux.HandleFunc("POST /api/play", s.authed(s.handlePlayStart))
	mux.HandleFunc("GET /api/play/{play_id}", s.authed(s.handlePlayStatus))
	mux.HandleFunc("POST /api/play/{play_id}/subtitles/{track_id}/prepare", s.authed(s.handlePrepareSubtitle))
	mux.HandleFunc("DELETE /api/play/{play_id}", s.authed(s.handlePlayCancel))
	mux.HandleFunc("GET /api/xsubs/{play_id}", s.handleExternalSubtitle) // URL assinada, sem sessão

	// estado
	mux.HandleFunc("GET /api/status", s.authed(s.handleStatus))

	// qualquer outra rota de /api: 404 em JSON
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "Endereço não encontrado.")
	})

	return s.recoverer(s.logRequests(s.secure(mux)))
}

// ---- middlewares ----------------------------------------------------------------------------

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				if rec == http.ErrAbortHandler {
					panic(rec)
				}
				s.log.Error("pânico em handler", "método", r.Method, "caminho", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "internal", "Algo deu errado. Tente de novo.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// logRequests registra método, caminho (sem query), status e duração. Não registra IP, cabeçalhos,
// corpo, tokens nem senhas.
func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" {
			return
		}
		if sw.status == 0 {
			sw.status = http.StatusOK
		}
		s.log.Info("requisição", "método", r.Method, "caminho", r.URL.Path, "status", sw.status,
			"ms", time.Since(start).Milliseconds())
	})
}

func (s *Server) secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// ---- autenticação por requisição --------------------------------------------------------------

type principal struct {
	Session *db.Session
}

func (p *principal) profile() db.Profile { return p.Session.Profile }

type authedFunc func(w http.ResponseWriter, r *http.Request, p *principal)

func tokenFromRequest(r *http.Request) (token string, fromCookie bool) {
	if h := r.Header.Get("Authorization"); len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:]), false
	}
	if c, err := r.Cookie(cookieName); err == nil && c.Value != "" {
		return c.Value, true
	}
	return "", false
}

// authed exige sessão válida, conferida NO BANCO a cada requisição: derrubar um aparelho vale na hora.
func (s *Server) authed(h authedFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, fromCookie := tokenFromRequest(r)
		if token == "" || len(token) > 200 {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Faça login para continuar.")
			return
		}
		sess, err := s.store.SessionByToken(r.Context(), auth.HashToken(token))
		if errors.Is(err, db.ErrNotFound) {
			if fromCookie {
				s.clearCookie(w, r)
			}
			writeError(w, http.StatusUnauthorized, "unauthorized", "Faça login para continuar.")
			return
		}
		if err != nil {
			s.internalError(w, "sessão", err)
			return
		}
		if time.Since(sess.LastUsedAt) > time.Minute {
			s.store.TouchSession(r.Context(), sess.ID)
		}
		h(w, r, &principal{Session: sess})
	}
}

func (s *Server) admin(h authedFunc) http.HandlerFunc {
	return s.authed(func(w http.ResponseWriter, r *http.Request, p *principal) {
		if !p.profile().IsAdmin {
			writeError(w, http.StatusForbidden, "forbidden", "Só o administrador pode fazer isso.")
			return
		}
		h(w, r, p)
	})
}

// ---- cookie e IP ----------------------------------------------------------------------------

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	first := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])
	return strings.EqualFold(first, "https")
}

func (s *Server) setCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: isHTTPS(r),
		// "Sem expiração por tempo": cookie persistente de ~10 anos. A validade real é a sessão no banco.
		MaxAge: 10 * 365 * 24 * 3600,
	})
}

func (s *Server) clearCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: cookieName, Value: "", Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: isHTTPS(r), MaxAge: -1,
	})
}

// clientIP descobre o IP do cliente para o limite de login. Conta `hops` proxies confiáveis que
// ACRESCENTAM ao X-Forwarded-For: o valor é o hops-ésimo a partir da direita (o que o proxy mais
// próximo da api viu); entradas à esquerda podem ser falsificadas pelo cliente e são ignoradas.
func clientIP(r *http.Request, hops int) string {
	if hops > 0 {
		xff := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
		if xff != "" {
			parts := strings.Split(xff, ",")
			i := len(parts) - hops
			if i < 0 {
				i = 0
			}
			if ip := strings.TrimSpace(parts[i]); ip != "" {
				return ip
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---- respostas ------------------------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

type errorBody struct {
	Error         string `json:"error"`
	Message       string `json:"message"`
	RetryAfterSec int    `json:"retry_after_sec,omitempty"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: code, Message: message})
}

// internalError registra o detalhe no log do servidor e devolve ao cliente só uma frase humana.
func (s *Server) internalError(w http.ResponseWriter, what string, err error) {
	s.log.Error("erro interno", "onde", what, "erro", err.Error())
	writeError(w, http.StatusInternalServerError, "internal", "Algo deu errado. Tente de novo.")
}

// decodeJSON lê o corpo (limitado) em dst. Em caso de erro já responde e devolve false.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "too_large", "O pedido é grande demais.")
			return false
		}
		writeError(w, http.StatusBadRequest, "bad_request", "Pedido inválido.")
		return false
	}
	return true
}

// ---- parâmetros -----------------------------------------------------------------------------

func validType(t string) bool { return t == "movie" || t == "tv" }

// intParam lê um inteiro de texto dentro de [min, max].
func intParam(s string, min, max int) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < min || n > max {
		return 0, false
	}
	return n, true
}

const maxTMDBID = 100_000_000

func badRequest(w http.ResponseWriter, msg string) {
	writeError(w, http.StatusBadRequest, "bad_request", msg)
}

// ---- estado ---------------------------------------------------------------------------------

// GET /api/status: indicadores simples, sem detalhes técnicos.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request, _ *principal) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()

	out := map[string]string{"search": "down", "streaming": "down", "database": "down"}
	if s.play.SearchOK() {
		out["search"] = "ok"
	}
	if err := s.streamer.Ping(ctx); err == nil {
		out["streaming"] = "ok"
	}
	if err := s.store.Ping(ctx); err == nil {
		out["database"] = "ok"
	}
	writeJSON(w, http.StatusOK, out)
}
