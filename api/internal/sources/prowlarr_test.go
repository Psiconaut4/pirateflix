package sources

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const prowlarrFake = `[
 {"title":"Mr.Robot.S01E01.1080p.WEB-DL.x264","size":1500000000,"seeders":40,"infoHash":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA","magnetUrl":"magnet:?xt=urn:btih:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa&dn=x","indexer":"A"},
 {"title":"Mr Robot S01E02 720p","size":900000000,"seeders":5,"infoHash":"","magnetUrl":"magnet:?xt=urn:btih:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","indexer":"B"},
 {"title":"Mr Robot S01E01 720p HDTV","size":500000000,"seeders":9,"infoHash":"cccccccccccccccccccccccccccccccccccccccc","magnetUrl":"","indexer":"C"},
 {"title":"Mr Robot S01E01 sem hash","size":1,"seeders":9,"infoHash":"","magnetUrl":"https://exemplo.invalid/baixar.torrent","indexer":"D"},
 {"title":"Outra Serie S01E01","size":1,"seeders":9,"infoHash":"dddddddddddddddddddddddddddddddddddddddd","magnetUrl":"","indexer":"E"}
]`

func TestProwlarrBuscaSerie(t *testing.T) {
	var gotKey, gotQuery, gotCat string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("X-Api-Key")
		gotQuery = r.URL.Query().Get("query")
		gotCat = r.URL.Query().Get("categories")
		_, _ = w.Write([]byte(prowlarrFake))
	}))
	defer srv.Close()

	p, err := NewProwlarr(ProwlarrConfig{BaseURL: srv.URL, APIKey: "chave-de-teste"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := p.Search(context.Background(), Query{TMDBID: 62560, Type: "series", Title: "Mr. Robot", Season: 1, Episode: 1})
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "chave-de-teste" || gotQuery != "Mr. Robot S01E01" || gotCat != "5000" {
		t.Fatalf("requisição inesperada: key=%q query=%q cat=%q", gotKey, gotQuery, gotCat)
	}
	// Só entram: o 1º (infoHash em maiúsculas) e o 3º (infoHash sem magnet). O 2º é outro episódio,
	// o 4º não tem infohash e o 5º é outra série.
	if len(got) != 2 {
		t.Fatalf("esperava 2 fontes, veio %d: %+v", len(got), got)
	}
	if got[0].InfoHash != strings.Repeat("a", 40) || got[0].Quality != Quality1080p || got[0].Seeds != 40 {
		t.Fatalf("fonte 0 incorreta: %+v", got[0])
	}
	if got[1].InfoHash != strings.Repeat("c", 40) || got[1].Magnet != "" {
		t.Fatalf("fonte 1 incorreta: %+v", got[1])
	}
}

func TestProwlarrChaveRecusadaNaoVazaChave(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	p, _ := NewProwlarr(ProwlarrConfig{BaseURL: srv.URL, APIKey: "segredo-123"})
	_, err := p.Search(context.Background(), Query{Type: "movie", Title: "Sintel", Year: 2010})
	if err == nil || strings.Contains(err.Error(), "segredo-123") {
		t.Fatalf("erro esperado sem a chave, veio: %v", err)
	}
}

func TestProwlarrExigeChave(t *testing.T) {
	if _, err := NewProwlarr(ProwlarrConfig{BaseURL: "http://x:1", APIKey: " "}); err == nil {
		t.Fatal("esperava erro sem chave")
	}
}
