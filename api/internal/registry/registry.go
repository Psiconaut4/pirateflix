// Package registry é o ÚNICO lugar onde os provedores de fontes são registrados (ferramenta
// de linha de comando, servidor de desenvolvimento e, depois, o serviço api).
package registry

import (
	"fmt"
	"os"

	"p4stream/api/internal/sources"
)

// FromEnv monta a lista de provedores conforme as variáveis de ambiente.
func FromEnv() ([]sources.Provider, error) {
	var ps []sources.Provider

	// 1) Lista manual em JSON: [{"tmdb_id":123,"infohash":"...","seeds":5,"quality":"1080p",...}]
	if path := os.Getenv("SOURCES_FILE"); path != "" {
		p, err := sources.NewStaticFromFile("manual", path)
		if err != nil {
			return nil, fmt.Errorf("SOURCES_FILE: %w", err)
		}
		ps = append(ps, p)
	}

	// 2) qBittorrent como provedor de busca (QBIT_PLUGINS escolhe os plugins do SEU qBittorrent)
	if url := os.Getenv("QBIT_URL"); url != "" {
		p, err := sources.NewQBit(sources.QBitConfig{
			BaseURL:  url,
			Username: os.Getenv("QBIT_USER"),
			Password: os.Getenv("QBIT_PASS"),
			Plugins:  os.Getenv("QBIT_PLUGINS"), // vazio = "enabled"
			Debug:    os.Getenv("QBIT_DEBUG") != "",
		})
		if err != nil {
			return nil, fmt.Errorf("QBIT_URL: %w", err)
		}
		ps = append(ps, p)
	}

	// 3) Prowlarr direto (API v1): devolve infohash e magnet estruturados. Sem chave, é ignorado
	//    (o Prowlarr é opcional: os plugins do qBittorrent seguem funcionando sozinhos).
	if url, key := os.Getenv("PROWLARR_URL"), os.Getenv("PROWLARR_API_KEY"); url != "" && key != "" {
		p, err := sources.NewProwlarr(sources.ProwlarrConfig{
			BaseURL: url,
			APIKey:  key, // só por variável de ambiente; nunca vai a log nem a erro
			Debug:   os.Getenv("QBIT_DEBUG") != "",
		})
		if err != nil {
			return nil, fmt.Errorf("PROWLARR_URL: %w", err)
		}
		ps = append(ps, p)
	}

	// 4) NOVO PROVEDOR: implemente sources.Provider (Name + Search) e acrescente aqui:
	//    ps = append(ps, meupacote.New(...))

	return ps, nil
}
