// Comando de linha para testar a agregação de fontes à mão. Os provedores são registrados em
// internal/registry (variáveis de ambiente: SOURCES_FILE, QBIT_URL, QBIT_USER, QBIT_PASS...).
//
// Exemplo:
//
//	docker compose --profile tools run --rm sources -tmdb 123 -type movie -title "Sintel" -year 2010 -lang pt-br,en
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"p4stream/api/internal/registry"
	"p4stream/api/internal/sources"
)

func main() {
	var (
		tmdb, year, season, episode int
		imdb, title, typ, langs     string
	)
	flag.IntVar(&tmdb, "tmdb", 0, "tmdb_id")
	flag.StringVar(&imdb, "imdb", "", "imdb id (ex.: tt1234567)")
	flag.StringVar(&title, "title", "", "título (para provedores de busca por texto)")
	flag.IntVar(&year, "year", 0, "ano")
	flag.StringVar(&typ, "type", "movie", "movie ou series")
	flag.IntVar(&season, "season", 0, "temporada")
	flag.IntVar(&episode, "episode", 0, "episódio")
	flag.StringVar(&langs, "lang", "", "idiomas de áudio preferidos, separados por vírgula")
	flag.Parse()

	providers, err := registry.FromEnv()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if len(providers) == 0 {
		fmt.Fprintln(os.Stderr, "nenhum provedor configurado (defina SOURCES_FILE e/ou QBIT_URL)")
		os.Exit(1)
	}

	var pref []string
	for _, l := range strings.Split(langs, ",") {
		if l = strings.ToLower(strings.TrimSpace(l)); l != "" {
			pref = append(pref, l)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	res := sources.NewAggregator(sources.Config{}, providers...).Search(ctx, sources.Query{
		TMDBID: tmdb, IMDbID: imdb, Type: typ, Season: season, Episode: episode,
		Title: title, Year: year, PreferredLangs: pref,
	})

	errs := map[string]string{}
	for name, err := range res.Errors {
		errs[name] = err.Error()
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(map[string]any{"sources": res.Sources, "errors": errs, "cached": res.Cached})
}
