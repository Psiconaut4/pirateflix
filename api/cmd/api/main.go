// Serviço api do Pirateflix (plan.md, seções 3.1, 11 e 12): autenticação por sessão, catálogo TMDB,
// minha lista, progresso, escolha de fonte e reprodução (URL de stream assinada).
//
// Configuração só por variáveis de ambiente (ver internal/config e o .env.example). Nenhum valor
// secreto é registrado em log.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"p4stream/api/internal/auth"
	"p4stream/api/internal/catalog"
	"p4stream/api/internal/config"
	"p4stream/api/internal/db"
	"p4stream/api/internal/httpapi"
	"p4stream/api/internal/play"
	"p4stream/api/internal/registry"
	"p4stream/api/internal/sources"
	"p4stream/api/internal/subtitles"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg, err := config.Load()
	if err != nil {
		// as mensagens citam só os NOMES das variáveis, nunca valores
		for _, line := range strings.Split(err.Error(), "\n") {
			log.Error("configuração inválida", "detalhe", line)
		}
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Open(ctx, cfg.DatabaseURL, log)
	if err != nil {
		log.Error("banco de dados", "erro", err.Error())
		os.Exit(1)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool, log); err != nil {
		log.Error("migrations", "erro", err.Error())
		os.Exit(1)
	}
	store := db.NewStore(pool)
	store.PurgeRevoked(ctx)

	if err := bootstrapAdmin(ctx, store, cfg, log); err != nil {
		log.Error("primeiro administrador", "erro", err.Error())
		os.Exit(1)
	}

	// Provedores de fontes. Sem nenhum, o catálogo e a conta seguem funcionando; só "reproduzir"
	// responde que a busca está fora do ar.
	providers, err := registry.FromEnv()
	if err != nil {
		log.Error("provedores de fontes", "erro", err.Error())
		providers = nil
	}
	if len(providers) == 0 {
		log.Warn("nenhum provedor de fontes configurado (QBIT_URL e/ou SOURCES_FILE): a busca de versões ficará fora do ar")
	}
	agg := sources.NewAggregator(sources.Config{}, providers...)

	cat := catalog.New(cfg.TMDBKey)
	if !cat.Configured() {
		log.Warn("TMDB_API_KEY não definida: o catálogo responderá que não está configurado")
	}

	// Legendas online (opcional): desligadas se faltar qualquer um dos três valores.
	osub := subtitles.NewOpenSubtitles(os.Getenv("OPENSUBTITLES_API_KEY"), os.Getenv("OPENSUBTITLES_USER"), os.Getenv("OPENSUBTITLES_PASS"))
	if osub == nil {
		log.Warn("OPENSUBTITLES_API_KEY/USER/PASS não definidos: legendas online desligadas (só as do torrent e as embutidas)")
	} else {
		log.Info("legendas online (OpenSubtitles) ligadas")
	}

	streamer := play.NewStreamerClient(cfg.StreamerURL)
	svc := play.NewService(play.Deps{
		Store: store, Catalog: cat, Agg: agg, Providers: len(providers), Streamer: streamer, Subs: osub,
		Secret: cfg.StreamSecret, TTL: cfg.StreamTTL, Log: log,
	})
	go svc.Janitor(ctx)

	api := httpapi.New(cfg, store, cat, svc, streamer, log)
	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           api.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      3 * time.Minute, // "versões" pode esperar a busca nos indexadores
		IdleTimeout:       2 * time.Minute,
		MaxHeaderBytes:    32 << 10,
	}
	go func() {
		log.Info("api no ar", "addr", cfg.Addr, "provedores", len(providers), "url_ttl_min", int(cfg.StreamTTL.Minutes()))
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("http", "erro", err.Error())
			stop()
		}
	}()

	<-ctx.Done()
	log.Info("encerrando")
	shut, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_ = srv.Shutdown(shut)
}

// bootstrapAdmin cria o primeiro perfil admin (ADMIN_USER/ADMIN_PASSWORD) quando não há perfis.
func bootstrapAdmin(ctx context.Context, store *db.Store, cfg config.Config, log *slog.Logger) error {
	n, err := store.CountProfiles(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}
	if cfg.AdminPass == "" {
		return errors.New("não há perfis e ADMIN_PASSWORD não está definida: não há como entrar")
	}
	if utf8.RuneCountInString(cfg.AdminPass) < 8 {
		return fmt.Errorf("ADMIN_PASSWORD curta demais (mínimo 8 caracteres)")
	}
	hash, err := auth.HashPassword(cfg.AdminPass)
	if err != nil {
		return err
	}
	if _, err := store.CreateProfile(ctx, cfg.AdminUser, hash, true); err != nil {
		return err
	}
	log.Info("perfil administrador criado a partir de ADMIN_USER/ADMIN_PASSWORD")
	return nil
}
