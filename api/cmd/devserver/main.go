// Servidor de DESENVOLVIMENTO: junta numa origem só a busca de fontes (agregador + provedores) e
// o streamer, para testar o fluxo completo no navegador: buscar -> escolher -> reproduzir.
// Faz o papel do futuro nginx (/ , /api/sources, /stream/*) e evita CORS.
//
// NÃO é o serviço api: sem autenticação, sem URL assinada. Só deve escutar em 127.0.0.1
// (o docker-compose publica a porta apenas no loopback).
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"p4stream/api/internal/registry"
	"p4stream/api/internal/sources"
)

//go:embed web/index.html web/sublogic.js
var webFS embed.FS

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	providers, err := registry.FromEnv()
	if err != nil {
		log.Error("provedores", "err", err)
		os.Exit(1)
	}
	if len(providers) == 0 {
		log.Error("nenhum provedor configurado (defina SOURCES_FILE e/ou QBIT_URL)")
		os.Exit(1)
	}
	names := make([]string, 0, len(providers))
	for _, p := range providers {
		names = append(names, p.Name())
	}

	target, err := url.Parse(env("STREAMER_URL", "http://127.0.0.1:18080"))
	if err != nil || target.Host == "" {
		log.Error("STREAMER_URL inválida")
		os.Exit(1)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1 // streaming: não acumular em buffer

	h := &handler{agg: sources.NewAggregator(sources.Config{}, providers...), log: log}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", h.index)
	mux.HandleFunc("GET /sublogic.js", h.sublogic)
	mux.HandleFunc("GET /api/sources", h.sources)
	for _, p := range []string{"/api/add", "/api/drop/", "/api/status", "/api/verify/", "/api/subs/", "/stream/", "/subs/"} {
		mux.Handle(p, proxy)
	}

	addr := env("ADDR", "127.0.0.1:8090")
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Info("devserver no ar", "addr", addr, "streamer", target.String(), "provedores", names)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shut)
}

type handler struct {
	agg *sources.Aggregator
	log *slog.Logger
}

func (h *handler) index(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/index.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(b)
}

func (h *handler) sublogic(w http.ResponseWriter, r *http.Request) {
	b, _ := webFS.ReadFile("web/sublogic.js")
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	_, _ = w.Write(b)
}

// GET /api/sources?title=Sintel&year=2010&type=movie&lang=pt-br,en[&tmdb=ID][&season=1&episode=2]
func (h *handler) sources(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	title := strings.TrimSpace(q.Get("title"))
	if title == "" {
		http.Error(w, "informe title", http.StatusBadRequest)
		return
	}
	atoi := func(k string) int { n, _ := strconv.Atoi(q.Get(k)); return n }
	typ := q.Get("type") // opcional: "movie", "series" ou vazio (qualquer)
	if typ != "series" && typ != "movie" {
		typ = ""
	}
	// Filtro de áudio opcional: por enquanto só "pt-br" e "en". Também passa a ser a preferência
	// do ranking.
	audio := strings.ToLower(strings.TrimSpace(q.Get("audio")))
	if audio != "pt-br" && audio != "en" {
		audio = ""
	}
	var pref []string
	if audio != "" {
		pref = []string{audio}
	}
	query := sources.Query{
		TMDBID: atoi("tmdb"), Type: typ, Season: atoi("season"), Episode: atoi("episode"),
		Title: title, Year: atoi("year"), PreferredLangs: pref, AudioHint: audio,
	}
	if query.TMDBID == 0 {
		// Sem catálogo TMDB neste servidor de teste: um ID sintético por título mantém o cache
		// do agregador separado por busca. Só provedores por texto (QBit) funcionam assim.
		query.IMDbID = fmt.Sprintf("dev:%s:%d", strings.ToLower(title), query.Year)
	}

	start := time.Now()
	res := h.agg.Search(r.Context(), query)
	total := len(res.Sources)
	list := sources.FilterAudio(res.Sources, audio) // o cache do agregador guarda a lista sem filtro
	if len(list) > 50 {
		list = list[:50]
	}
	errs := map[string]string{}
	for name, err := range res.Errors {
		errs[name] = err.Error()
	}
	h.log.Info("busca", "title", title, "year", query.Year, "fontes", len(list), "erros", len(errs),
		"cached", res.Cached, "ms", time.Since(start).Milliseconds())

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"sources": list, "errors": errs, "cached": res.Cached, "took_ms": time.Since(start).Milliseconds(),
		"total": total, "hidden_by_audio": total - len(sources.FilterAudio(res.Sources, audio)),
		"warnings": res.Warnings, // avisos dos plugins (texto de terceiros: a página só exibe como texto)
	})
}
