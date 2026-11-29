\# PIRATEFLIX — Plataforma de Streaming P2P (nome do produto definido em 29/11/2026; o nome técnico `p4stream` segue nos serviços e volumes do Docker por enquanto, para não perder os volumes existentes)



\## 1. Objetivo



Desenvolver uma plataforma própria de streaming, hospedada em uma VPS e executada integralmente em Docker.



A aplicação terá uma interface web otimizada para Smart TVs, permitindo pesquisar filmes, localizar fontes BitTorrent e reproduzir conteúdos progressivamente, sem exigir o download completo ou armazenamento permanente dos arquivos.



\## 2. Definição da stack tecnológica



A primeira etapa do projeto será uma análise técnica comparativa para escolher a melhor stack, considerando desempenho, consumo de RAM e CPU, facilidade de manutenção, compatibilidade e escalabilidade.



Avaliar especialmente:



\- \*\*Rust:\*\* backend e gerenciamento do motor de streaming, priorizando eficiência e segurança de memória.

\- \*\*Node.js / TypeScript:\*\* alternativa para backend e integração com bibliotecas do ecossistema JavaScript.

\- \*\*Vue 3 + TypeScript:\*\* frontend da aplicação.

\- \*\*Tailwind CSS:\*\* estilização da interface.

\- \*\*libtorrent:\*\* motor BitTorrent convencional.

\- \*\*WebTorrent:\*\* alternativa de implementação P2P.

\- \*\*Shaka Player / Video.js:\*\* reprodução de mídia.

\- \*\*TMDB API:\*\* catálogo, metadados, pôsteres e informações dos filmes.

\- \*\*PostgreSQL:\*\* persistência de usuários, favoritos e histórico, caso necessário.



Não assumir previamente que Rust é a melhor escolha para todos os componentes. Avaliar também a integração com bibliotecas nativas e a complexidade operacional.



\### 2.1 Stack definida (Fase 1 concluída)



| Componente | Escolha |
|---|---|
| Backend (api) | \*\*Go\*\*: net/http + chi, pgx + sqlc, migrations com goose |
| Torrent Engine (streamer) | \*\*Go + anacrolix/torrent\*\* |
| Entrega de mídia | http.ServeContent (HTTP Range) para reprodução direta; \*\*ffmpeg\*\* para remux/HLS e conversão de legendas para WebVTT |
| Frontend | Vue 3 + TypeScript + Tailwind CSS, com navegação espacial (D-pad) |
| Player | \*\*Shaka Player\*\* (HLS + progressivo) |
| Catálogo | TMDB API |
| Banco de dados | PostgreSQL |
| Proxy reverso | Nginx + HTTPS |



\### 2.2 Justificativa



\- O gargalo de streaming via torrent é a rede (swarm e link da VPS), não a CPU. A vantagem bruta do libtorrent em C++ não aparece nessa escala.

\- Rust + libtorrent (C++) exigiria manter a ponte FFI por conta própria: os bindings existentes (libtorrent-sys, lt-rs) não são mantidos (última versão do libtorrent-sys é de 2022) e a build depende de Boost/OpenSSL. Isso contraria a diretriz de simplicidade.

\- A anacrolix/torrent já resolve o núcleo do problema: Reader por arquivo (io.ReadSeeker) com readahead prioriza as peças próximas da posição de leitura. Junto com http.ServeContent, isso entrega HTTP Range e seek prontos.

\- O storage é plugável, o que permite um cache em disco com cota por sessão e limpeza automática.

\- Caso de uso validado em produção: o TorrServer (streaming de torrent para Smart TV) é feito em Go sobre essa biblioteca.

\- Uma linguagem só para backend e motor, com desenvolvimento e manutenção mais rápidos. O consumo de RAM do GC é controlável com GOMEMLIMIT.



\### 2.3 Alternativas avaliadas



\- \*\*Rust + librqbit:\*\* plano B. Usa menos RAM e já serve streaming por HTTP, mas o uTP ainda é experimental (9.0 beta) e o projeto depende essencialmente de um mantenedor. Passa a ser a escolha se o spike em Go falhar nos critérios ou se a RAM for o fator crítico.

\- \*\*Rust + libtorrent (C++):\*\* descartado (FFI, bindings abandonados, build complexa).

\- \*\*Node.js + WebTorrent:\*\* descartado no servidor (consome mais RAM, e peers WebRTC são raros nos swarms comuns).



\## 3. Arquitetura da aplicação



Aplicação modular, containerizada e executada em uma VPS utilizando Docker Compose.



Componentes previstos:



1\. \*\*Frontend:\*\* interface cinematográfica, responsiva e otimizada para televisores.

2\. \*\*Backend:\*\* API responsável por catálogo, sessões, gerenciamento e comunicação entre componentes.

3\. \*\*Torrent Engine:\*\* mecanismo de conexão BitTorrent e recebimento progressivo de arquivos.

4\. \*\*Media Server:\*\* entrega dos conteúdos ao player via HTTP Range ou HLS, conforme necessidade.

5\. \*\*Banco de dados:\*\* persistência de informações da aplicação.

6\. \*\*Proxy reverso:\*\* Nginx com HTTPS e roteamento dos serviços.



\### 3.1 Desenho definido



```
[Navegador da TV] --HTTPS--> nginx --+-- /           -> web      (Vue 3, estático)
                                     +-- /api/*      -> api      (Go)
                                     +-- /stream/*   -> streamer (Go + anacrolix + ffmpeg)

api --REST interno--> streamer
api --> PostgreSQL
streamer: porta P2P (TCP/UDP) exposta direto, fora do nginx
```



\- \*\*Dois serviços Go no mesmo monorepo\*\* (api e streamer). Isso permite limites próprios de memória e CPU para o motor, reinício do motor sem derrubar a API e isolamento da porta P2P.

\- \*\*api:\*\* autenticação, catálogo/busca TMDB com cache, usuários, favoritos, histórico e controle de sessões simultâneas. Cria a sessão de playback no streamer e devolve uma \*\*URL de stream assinada (HMAC, validade curta)\*\*, já que o elemento de vídeo da TV não envia header de autorização.

\- \*\*streamer:\*\* recebe magnet/infohash, seleciona o arquivo de vídeo e entrega na seguinte ordem de preferência:

   1. Reprodução direta (MP4/H.264/AAC) via HTTP Range, sem custo de CPU.

   2. Remux com ffmpeg (vídeo copiado, áudio convertido para AAC) para HLS/fMP4 quando o container ou o áudio forem incompatíveis.

   3. Transcodificação de vídeo apenas como último recurso, limitada a uma por vez.

\- \*\*Buffer:\*\* cache em disco com cota por sessão e um processo de limpeza que remove torrent e arquivos temporários após um tempo ocioso. Limites globais de banda e conexões são configurados no motor.

\- \*\*Monitoramento:\*\* endpoint /metrics (Prometheus) nos dois serviços: sessões ativas, peers, buffer, banda e RAM.



\## 4. Funcionalidades



\- Catálogo dinâmico integrado ao TMDB.

\- Busca por filmes, séries, gêneros e títulos.

\- Integração com fontes BitTorrent.

\- Download progressivo com priorização de peças.

\- Reprodução enquanto os dados são recebidos.

\- Buffer temporário e limpeza automática.

\- Player integrado com controles de reprodução.

\- Suporte a legendas e múltiplas faixas de áudio quando disponíveis.

\- Histórico e favoritos.

\- Gerenciamento de sessões simultâneas.

\- Interface otimizada para controle remoto de Smart TV.



\## 5. Requisitos técnicos



\- Não exigir armazenamento permanente de filmes.

\- Minimizar utilização de RAM e CPU.

\- Priorizar reprodução sem transcodificação quando possível.

\- Suportar HTTP Range e reprodução progressiva.

\- Implementar gerenciamento de buffer e cache temporário.

\- Controlar consumo de banda e recursos.

\- Isolar serviços em containers Docker.

\- Implementar autenticação e proteção dos endpoints.

\- Garantir limpeza de arquivos temporários.

\- Monitorar desempenho e sessões ativas.



\## 6. Etapas de desenvolvimento



\*\*Fase 1 — Pesquisa e decisões arquiteturais\*\*

Comparar Rust e Node.js, avaliar motores BitTorrent, players e definir a stack definitiva.

\*\*Status:\*\* stack definida (ver seções 2.1 a 2.3). Spike do streamer concluído e aprovado no navegador do PC com um torrent de conteúdo livre (Sintel); resultados na seção 8. Pendente: validar na Smart TV. Critérios usados:

\- Primeiro frame em menos de \~10 s em torrent saudável.

\- Seek para o meio do filme voltando a tocar em menos de \~5 s.

\- RAM do streamer abaixo de \~150 MB com um stream ativo.

\- Arquivos temporários removidos após o tempo ocioso.

\- Requisição com Range respondendo 206 Partial Content.

Os números acima são metas iniciais, a validar no spike.



\*\*Fase 2 — Infraestrutura\*\*

Preparar Docker Compose, proxy reverso, domínio, HTTPS e estrutura dos serviços.



\*\*Fase 3 — Aplicação\*\*

Desenvolver frontend, backend, catálogo e sistema de busca.



\*\*Fase 3b — Experiência e interface (UX/UI)\*\*

Interface no estilo dos serviços de streaming (referência de organização: Netflix e Jellyfin), simples e intuitiva, sem nenhum elemento técnico à vista (terminal, log, JSON, infohash). Tela de exibição, tela de configurações simples, séries com temporadas e lista de episódios, navegação anterior/próximo e lista salva de "continuar assistindo". Detalhamento completo na **seção 11**. Roda junto com a Fase 3 (a api e o banco alimentam a interface) e antes da Fase 5.



\*\*Fase 4 — Motor de streaming\*\*

Implementar integração BitTorrent, recebimento progressivo, buffer temporário e entrega HTTP ao player.



\*\*Fase 5 — Interface e otimização\*\*

Aprimorar experiência na Smart TV, compatibilidade, desempenho e gerenciamento de sessões.



\## 7. Escopo inicial

O foco é entregar primeiro uma aplicação de streaming funcional, estável, eficiente e independente, com arquitetura preparada para futuras expansões.



\*\*Diretriz principal:\*\* priorizar simplicidade arquitetural, desempenho, baixo consumo de recursos e facilidade de evolução. Todo o sistema deverá funcionar em containers Docker na VPS.



## 8. Resultado do spike do streamer (Fase 1, 29/11/2026)

**Código:** `streamer/` (Go 1.27.4, anacrolix/torrent v1.63.0, http.ServeContent). Cache em disco por infohash, sem mmap, readahead de 16 MB, limpeza por ociosidade (janitor). Sem autenticação: o spike escuta só em 127.0.0.1 por padrão.

**Cenário:** Sintel (Blender Foundation, CC-BY), MP4 H.264 de ~123 MB, PC com Windows, rede doméstica, 1 stream, ~25 a 30 seeders.

| Critério | Meta | Resultado | Situação |
|---|---|---|---|
| Primeiro frame (navegador) | < ~10 s | 4,4 s | Aprovado |
| Seek para 50% (navegador) | < ~5 s | 1,3 s (HTTP isolado: 0,59 s até o 1º byte) | Aprovado |
| RAM do streamer | < ~150 MB | 83 a 101 MB (working set), heap Go de 9 a 19 MB | Aprovado |
| Limpeza após ociosidade | remover | torrent e diretório removidos, sem erro | Aprovado |
| Range → 206 | 206 | 206 Partial Content com Content-Range | Aprovado |

Outras medições: metadados do magnet em 1 a 5 s; partida a frio (adicionar → 1º MB) de ~6 s em 3 tentativas, com um caso isolado de 12,4 s no primeiro arranque; vazão de ~7,6 MB/s.

**Limitações e pendências:**
- Smart TV: testada pelo IP da rede (`ADDR=0.0.0.0:8080`). Métricas iguais às do navegador do PC (primeiro frame, seek e RAM da tabela acima), então as etapas de medição na TV ficam dispensadas.
- Amostra pequena: 1 torrent, 1 stream, Windows. Repetir na VPS Linux e com vários streams simultâneos (RAM e banda).
- Só reprodução direta (MP4/H.264/AAC). Remux/HLS com ffmpeg, áudio incompatível e MKV ainda não testados (ffmpeg não instalado).
- Faltam cota de disco por sessão, limites globais de banda e conexões e /metrics
- Plano B (Rust + librqbit) não foi acionado: nenhum critério falhou.



## 9. Idiomas, legendas e áudio (requisitos)

- **Idioma da interface e do catálogo:** o TMDB aceita o parâmetro `language` (ex.: pt-BR, en-US). Metadados no idioma preferido do usuário, com fallback em inglês.
- **Busca multilíngue:** o usuário deve achar um filme pelo título traduzido ou pelo original. A API do TMDB tem títulos alternativos e traduções, mas o comportamento exato da busca **precisa ser validado com testes reais na Fase 3** (não confirmado).
- **Legendas:** múltiplos idiomas por filme, seleção no player e idioma preferido salvo no perfil. Formato de entrega: WebVTT (SRT e outros convertidos pelo ffmpeg). Caso de teste: o torrent do Sintel traz `.srt` em 9 idiomas (de, en, es, fr, it, nl, pl, pt, ru).
- **Múltiplos áudios:** o `<video>` simples da maioria das TVs não deixa trocar a faixa. A troca exige HLS com áudio alternativo gerado pelo ffmpeg (etapa 2 da entrega de mídia). Ainda não testado.



## 10. Decisões: fonte de magnets e provedor de legendas

### 10.1 Fonte de magnets
Vai ser inspirado no Torrentio, podemos analisar a possibilidade de usar o torrentio direto ou adicionar provedores manualmente.
O TMDB fornece apenas o catálogo, não o torrent. Decisão: um modelo de fontes plugável, em que o catálogo mostra os filmes do TMDB.

- **Estrutura:** tabela `sources` (tmdb_id, infohash/magnet, idioma do áudio e qualidade) e uma interface `SourceProvider` na api. Novas fontes entram sem mudar o resto do sistema.
- **Provedores iniciais:** (começar com os mais essenciais e depois ir expandindo)
1. YTS (Filmes compactos em inglês)
2. EZTV (Séries de TV em inglês)
3. RARBG (Acervo geral de filmes e séries)
4. 1337x (Catálogo geral variado)
5. ThePirateBay (Acervo geral variado)
6. KickassTorrents (Acervo geral)
7. TorrentGalaxy (Lançamentos e packs de séries)
8. MagnetDL (Catálogo geral)
9. HorribleSubs (Animes)
10. NyaaSi (Animes e conteúdo asiático)
11. TokyoTosho (Animes)
12. AniDex (Animes)
13. Rutor (Russo / Multiáudio)
14. Rutracker (Russo / Multiáudio e títulos raros)
15. Comando (Português / Dublado e Dual Áudio)
16. BluDV (Português / Dublado e Dual Áudio)
17. Torrent9 (Francês)
18. ilCorSaRoNeRo (Italiano)
19. MejorTorrent (Espanhol)
20. Wolfmax4k (Espanhol)
21. Cinecalidad (Espanhol / Latino)
22. BestTorrents (Francês)
23. Internet Archive
  


### 10.1.1 Indexadores: padrão de agregação (inspirado no Torrentio)

Referência: o Torrentio (addon do Stremio) consulta vários indexadores por IMDb ID, em paralelo, e devolve uma lista de fontes ranqueada. Adotamos o padrão de arquitetura e o conjunto de fontes:

- **Busca por ID:** consulta sempre por tmdb_id/IMDb ID, nunca por texto livre, para reduzir falsos positivos no pareamento.
- **Consulta paralela com timeout por provedor** (valor inicial ~5 s, a validar). Falha isolada: um provedor fora do ar não derruba a busca.
- **Interface `SourceProvider`:** cada provedor só implementa a busca por ID e a normalização para um formato comum (título, ano, idioma do áudio, qualidade 720p/1080p/4K, codec, tamanho, seeds, infohash).
- **Deduplicação por infohash** e **ranqueamento** por idioma preferido, qualidade, seeds e tamanho.
- **Filtro de saúde:** descartar fontes sem seeds ou com infohash inválido.
- **Cache por tmdb_id** com TTL curto (valor a definir), para não repetir consultas a cada abertura de tela.
- Analisar a possibilidade de usar o Torrentio no Mystreaming ou os provedores de forma manual mesmo

### 10.2 Provedor de legendas

Interface `SubtitleProvider`, com esta ordem de preferência:

1. **Legendas no próprio torrent** (`.srt`, `.vtt`, `.ass`): converter para WebVTT.
2. **Legendas embutidas em MKV:** extrair com ffmpeg.
3. **OpenSubtitles (API REST em opensubtitles.com):** provedor externo principal, por ser o mais usado, com muitos idiomas e busca por IDs (TMDB/IMDb).
4. **Fallback futuro:** SubDL ou similar, plugado na mesma interface (termos e cobertura a verificar antes).

**Regras de uso do OpenSubtitles:**
- Chave de API em variável de ambiente/secret da VPS. Nunca no repositório, no plano ou em conversas.
- Cache no servidor: 1 download por filme + idioma, para economizar a cota.
- O limite de requisições é por IP (segundo o fórum oficial): usar uma única chave por sistema e fazer backoff em respostas 429.

**A confirmar antes de implementar (não inventar valores):**
- Cota vigente de downloads para conta gratuita e VIP. Fontes de terceiros divergem (200/dia, 100/dia, relato de redução para 10/dia).
- Se uso em plataforma comercial exige plano profissional (a documentação cita planos para aplicações comerciais).
- Termos de uso vigentes. Responsável: quem criar a conta de desenvolvedor, consultando a documentação oficial.

### 10.3 Impacto nas fases
- **Fase 3 (aplicação):** modelo `sources`, interfaces `SourceProvider` e `SubtitleProvider`, busca de fontes por ID com normalização, deduplicação por infohash, ranqueamento e cache (seção 10.1.1), busca multilíngue no TMDB, seleção de legenda no player.
- **Fase 4 (motor):** extração e conversão de legendas, HLS com áudio alternativo, remux com ffmpeg.
- **Próximo passo imediato:** instalar o ffmpeg e validar MKV/áudio incompatível e legendas WebVTT.

### 10.5 Docker e Coolify (Fase 2, início; 29/11/2026)

Arquivos na raiz: `docker-compose.yml`, `.env.example`, `.gitignore`; `streamer/Dockerfile` e `api/Dockerfile` (ferramenta `sources`, por enquanto).
- **Serviços:** `streamer` (Go + ffmpeg, usuário não root, volume de cache em disco, healthcheck), `qbittorrent` (imagem linuxserver, usado só como motor de busca; plugins e config no volume `/config`) e `sources` (ferramenta de teste, profile `tools`).
- **Exposição:** só a porta P2P do streamer (42069 TCP/UDP) é pública. O HTTP do streamer e a WebUI do qBittorrent são publicados apenas em `127.0.0.1` da VPS (portas 18080 e 18081), acessíveis por túnel SSH. Não atribuir domínio a esses serviços no Coolify. O qBittorrent exige login (a API responde 403 sem credenciais). Atenção: a porta da WebUI dentro e fora do container deve ser a mesma (`WEBUI_PORT` = porta publicada), senão o qBittorrent responde 401 "Unauthorized" por divergência de porta no cabeçalho Host (erro encontrado e corrigido em 29/11/2026; a nota anterior que atribuía o 401 à falta de login estava errada).
- **Segredos:** `QBIT_USER`/`QBIT_PASS` só nas variáveis de ambiente do Coolify. Os plugins de busca são instalados manualmente pelo operador na WebUI.
- **Verificado localmente (Docker Desktop):** as duas imagens compilam; a stack sobe; streamer saudável, ffmpeg 8.1.3 e Python 3.14 presentes (no streamer e no qBittorrent, respectivamente); legendas do Sintel em WebVTT (26 cues em 9 idiomas) e `offset_ms` funcionando dentro do container; limpeza após `drop` ok; a ferramenta `sources` alcança o qBittorrent pela rede interna.
- **Não verificado:** deploy no Coolify/VPS Linux; `QBit` com login real e plugins instalados; RAM e vários streams na VPS. Os limites `STREAMER_MEM_LIMIT=768m` e `STREAMER_GOMEMLIMIT=512MiB` são pontos de partida, não medidos. Imagem `latest` do qBittorrent: fixar uma versão antes de produção.
- **Pendente da Fase 2:** nginx + HTTPS, serviço `api` HTTP, banco PostgreSQL. (O serviço `prowlarr` já foi adicionado: seção 10.9. O `.env.example` agora existe, só com campos vazios.)

**Primeiro teste real do `QBit` (qBittorrent 5.3.1, 29/11/2026):**
- Bug corrigido: o qBittorrent 5.x responde **204 sem corpo** ao login bem-sucedido (e 401 à falha); o provedor só aceitava `200` + `Ok.` e reportava "login recusado" com a senha certa. Agora aceita as duas formas, com teste.
- Com isso a busca real funciona de ponta a ponta (login, busca, coleta, limpeza). Modo de diagnóstico: `QBIT_DEBUG=1`.
- **Limitação encontrada:** os 2 resultados da busca de teste vieram como links `http(s)` de `.torrent`, não magnets, e o provedor os descarta (resultado: 0 fontes). Solução possível, ainda NÃO implementada e a decidir: baixar o `.torrent` e calcular o infohash (e trackers), com proteção contra SSRF (bloquear IPs privados/loopback, limite de tamanho e de downloads, timeout).

### 10.6 Teste de ponta a ponta: busca (qBittorrent) + streamer (29/11/2026)

**Ferramenta:** `api/cmd/devserver` (serviço `devserver`, profile `dev`; `docker compose --profile dev up -d --build devserver`; abre em `http://127.0.0.1:18090`). Serve a página de teste, expõe `GET /api/sources` (agregador + provedores) e repassa `/api/add`, `/stream/`, `/subs/` ao streamer, numa origem só (papel do futuro nginx). Sem autenticação, só 127.0.0.1. Os provedores agora são registrados em `api/internal/registry`.

**Medições por HTTP (sem navegador), busca "Sintel 2010" com plugins reais do operador:**
- Busca: 2,4 s; segunda busca vem do cache. O plugin devolveu 21 resultados aceitos pelo provedor e o agregador reduziu a 3 fontes (após deduplicação por infohash e filtro de seeds; não foi separado quanto cada etapa removeu).
- Release 1080p (22 seeds): metadados em 4,6 s; primeiro byte (Range 0-1023) em 1,1 s; **Range no meio do arquivo em 8,4 s (acima da meta de ~5 s; amostra única, repetir no navegador)**. Respostas `206 Partial Content` com `Content-Range` corretos, via proxy.
- Arquivo: **MKV**, vídeo H.264 Main, áudio **AAC LC estéreo** (codecs compatíveis com navegador/TV; o container MKV é que pode não ser), mais **11 legendas SRT embutidas** na faixa do MKV. Legendas externas no torrent: nenhuma.

**Campos da busca (ajuste de 29/11/2026):** só o título é obrigatório. Ano, tipo (filme/série/qualquer), temporada, episódio e idioma de áudio são opcionais. Sem tipo, o `QBit` usa a categoria `all` do qBittorrent; com "Série" usa `tv` e com "Filme" usa `movies`, e essas categorias restringem a busca aos plugins que as suportam (teste: "Mr Robot" com tipo qualquer devolveu 25 fontes, com tipo série 0, porque os 2 resultados vieram só como link `.torrent`). Quando só há links `.torrent`, a busca agora avisa o motivo em vez de mostrar "sem resultados". Houve uma busca ("Sintel" sem ano) que devolveu 0 fontes depois de 15 s no devserver e não se repetiu; causa não identificada.

**Achados:**
1. Legendas embutidas em MKV (seção 10.2, item 2) **não são expostas**: o `<video>` não as mostra e o `/subs` só lê arquivos de legenda separados. Extrair com ffmpeg exige ler o arquivo todo (as legendas ficam intercaladas no MKV), ou seja, baixar o filme inteiro: decisão de projeto pendente.
2. Reprodução de MKV no navegador/TV: **a validar**. O remux para MP4/HLS (seção 3.1) ainda não existe.
3. Releases com `.torrent` por link http (sem magnet) seguem descartadas pelo provedor `QBit` (ver 10.4).

### 10.7 Idioma nos resultados e proteção contra arquivos maliciosos (29/11/2026)

**Idioma:** a busca tem um seletor de áudio com **"Qualquer", "pt-br" e "en"** (só esses por enquanto). O resultado mostra o idioma em cada linha. O idioma é **deduzido do nome da release** (`api/internal/sources/release.go`): marcas explícitas (`dublado`, `pt-br`, `eng`, `english`) valem como declaradas; `dual` vira pt-br+en e a **ausência de marca vira `en`**, ambos marcados com `*` (inferido). Marca de outro idioma (french, german, multi...) deixa o idioma desconhecido (`?`). Limitação conhecida: um filme estrangeiro sem marca no nome aparece como `en*` por engano. O idioma **real** só aparece depois de abrir o torrent: o relatório do arquivo lista as faixas de áudio e de legenda lidas pelo ffprobe, e avisa quando o filtro pedido não existe no arquivo. Teste real: nos plugins do operador, as buscas "Sintel" e "Mr Robot" não devolveram nenhuma release com marca de português, então o filtro pt-br oculta tudo (a página informa quantas fontes foram ocultas).

**Proteção, em camadas (reduz o risco; NÃO o elimina):**
1. *Nome e tamanho, na busca, sem rede* (`release.go`): extensão de executável/script, "keygen/activator", ou arquivo compactado/imagem; "installer/setup/codec pack"; tamanho abaixo de 30 MB. Cada fonte recebe `risk` = `ok`, `suspect` (pede confirmação) ou `blocked` (botão desativado), com os motivos. Fontes de risco ficam no fim da lista.
2. *Lista de arquivos do torrent, antes de baixar conteúdo* (`streamer/safety.go`, em `/api/add`): torrent com executável/script ou sem vídeo é **bloqueado** (a sessão é removida e nada é baixado); com arquivo compactado, vídeo minúsculo ou vídeo < 70% do conteúdo é **suspeito**.
3. *Arquivo de vídeo, antes de servi-lo* (`streamer/verify.go`): (a) **assinatura real** dos primeiros bytes (barra executável PE/ELF, script, ZIP/RAR/7z, PDF, HTML disfarçados de vídeo); mede-se ~0,65 s e é bloqueante; (b) **ffprobe em segundo plano** confirma um stream de vídeo válido e lista as faixas (~8 a 15 s num torrent frio, por isso não bloqueia o início); se reprovar, `/stream` passa a responder 403. O `/stream` só serve extensões de vídeo (qualquer outra: 400).

**Medições:** a primeira versão fazia o ffprobe de forma bloqueante e levou 15,1 s antes do primeiro byte; a versão em duas etapas libera o `/stream` em ~0,65 s e o ffprobe termina em ~8 s em segundo plano.

**O que isto NÃO garante:**
- Um arquivo de mídia válido, mas malformado para explorar uma falha do decodificador (navegador/TV) ou do ffmpeg, passa pelas verificações. Mitigação: ffmpeg/ffprobe rodam num container sem privilégios; manter as imagens atualizadas.
- Malware dentro de arquivos compactados: o streamer não os abre, e torrents que só têm compactados são bloqueados ou marcados como suspeitos.
- Falha técnica do ffprobe (ausente, tempo esgotado) **não** reprova o arquivo (fica só a verificação da assinatura, com aviso); só reprova quando o ffprobe diz que o arquivo é inválido ou não tem vídeo.
- As heurísticas têm falso positivo ("The Installer" fica suspeito) e falso negativo. Os limites (30 MB, 70%) são palpites iniciais.
- Não há consulta a listas de reputação de infohash.
- Não verificado de ponta a ponta: o caminho de **reprovação** (nenhum torrent malicioso foi usado; só testes unitários com amostras de bytes e de saída do ffprobe).
- Seeks: o operador relatou seeks um pouco mais lentos que no spike (1,3 s); a causa não foi medida (hipóteses: container MKV, menos seeders, o salto extra pelo proxy do devserver).

### 10.8 Legendas por idioma, seleção automática e correções da busca (29/11/2026)

**Legendas:** o seletor da página oferece "automática" (padrão), "nenhuma" e uma opção por faixa (arquivos `.srt` do torrent e legendas embutidas no vídeo), com o idioma em português.
- *Automática* (`api/cmd/devserver/web/sublogic.js`, 9 testes em Node): decide pelo **áudio real** do arquivo (ffprobe). Áudio em português: sem legenda. Senão, português. Senão, inglês (se o áudio não for inglês). Entre faixas do mesmo idioma, evita a "forçada" e prefere a marcada como brasileira; arquivo de legenda tem prioridade sobre embutida. A página mostra o motivo.
- *Embutidas* (`streamer/subs_embedded.go`): `POST /api/subs/{ih}?file=N` inicia, `GET /api/subs/{ih}?file=N` informa estado e progresso, `GET /subs/{ih}?file=N&track=S` entrega o WebVTT (com `offset_ms`). Um único ffmpeg lê o arquivo UMA vez e gera todas as faixas de texto (PGS/DVD, em imagem, não convertem). **Custo: baixa o arquivo inteiro**, por isso só roda quando uma legenda embutida é escolhida (manual ou automática); no máximo 2 extrações simultâneas; timeout de 20 min (`SUBS_EXTRACT_TIMEOUT_MIN`); cancelada se o torrent for removido.
- *Medido (Sintel, MKV 550 MB):* 70 s para extrair 11 de 11 faixas; a faixa `por` saiu correta (26 cues); `offset_ms` ok; `track` inexistente 409, inválido 400. **Não verificado:** o seletor e a escolha automática no navegador (só a sintaxe do JS e a lógica em Node).

**Bug da busca, corrigido:** o provedor `QBit` exigia a frase do título inteira e em sequência no nome da release; a busca "american pie dublado" recebia 31 resultados (29 com magnet) do qBittorrent e descartava todos. Agora exige **todas as palavras** do título, em qualquer ordem. Resultado real: "american pie dublado" devolve 7 fontes únicas (os 29 magnets se reduzem por infohash duplicado e seeds = 0).

**Filtro pt-br e a busca:** com o filtro de áudio pt-br, "dublado" é acrescentado ao **texto da busca** (`Query.AudioHint`), sem virar exigência do título, e entra na chave de cache. Sem isso os índices devolviam só as releases mais populares (em inglês).

**Avisos dos plugins:** um plugin com problema publica uma "linha de resultado" de erro (seeds = -1, sem magnet). Isso agora aparece na página como **aviso do plugin** (antes era descartado em silêncio). Estado do qBittorrent do operador em 29/11/2026: os plugins `jackett` e `prowlarr` estão ativados mas **sem chave de API** (campo com o texto-modelo) e apontam para `127.0.0.1`, que dentro do container é o próprio container; nenhum Jackett/Prowlarr roda no PC do operador. Para usá-los é preciso rodá-los como serviços do compose (URL `http://prowlarr:9696` ou `http://jackett:9117`) e preencher `api_key` e `url` nos JSON de `/config/qBittorrent/nova3/engines/`. **Decisão tomada (29/11/2026): Prowlarr, só ele** (ver 10.9); o plugin `jackett` do qBittorrent deve ser desativado, para não gerar linhas de erro.

**Limitações conhecidas:** a heurística de idioma erra em casos como "ITA ENG" (pode ser áudio italiano com legenda em inglês); resultados de conteúdo adulto podem aparecer em buscas genéricas (ex.: "american pie") e não há filtro para isso; links `.torrent` (http) continuam ignorados.

### 10.4 Status de implementação (29/11/2026)

**Verificação (29/11/2026):**
- Módulo `api`: compila; `go vet` e `go test` passam (provedores falsos e um qBittorrent falso, sem rede). O `QBit` contra um qBittorrent real ainda não foi testado: os endpoints seguem a WebUI API v2 e devem ser conferidos na versão instalada.
- Streamer, legendas (teste real com o Sintel): as 9 legendas foram detectadas com o idioma certo e entregues em WebVTT válido (HTTP 200, `text/vtt`, 25 a 26 cues cada). Acentos (pt) e cirílico (ru) saíram corretos. Entradas inválidas: `file` inválido → 400, infohash desconhecido → 404. `go test` do streamer passa. Não verificado: a página de teste no navegador/TV (seletor de legenda e botões de sincronia) e legendas em outras codificações.
- Bug encontrado e corrigido: `Sintel.it.srt` tem o byte `0x9D` ("più"), indefinido em Windows-1252; com `-sub_charenc CP1252` o ffmpeg descartava o cue inteiro (25 de 26). Agora o Windows-1252 é decodificado no Go e o byte inválido é descartado e registrado no log (26 de 26). Limitação: arquivos em outras codificações (CP1251, ISO-8859-2...) saem com texto errado; falta detecção de codificação.
- Sincronia da legenda: `GET /subs/{ih}?file=N&offset_ms=±N` (limite ±600000 ms; positivo atrasa, negativo adianta). Cue que termina antes de 0 é removido e início negativo vira 0. Testado: +1500 ms desloca os tempos corretamente e valores inválidos dão 400. Ajuste de deriva por taxa (ex.: 23,976 vs 25 fps) não existe; só deslocamento fixo. O valor ajustado por filme ainda não é salvo (cabe ao perfil do usuário na api, Fase 3).

**Escrito:**
- ffmpeg 9.1 (Gyan.FFmpeg) instalado via winget, com `aac`, `libx264` e `webvtt` confirmados.
- `streamer/subs.go`: lista legendas `.srt/.vtt/.ass/.ssa` do torrent (campo `subtitles` em `/api/add`, idioma lido do nome do arquivo) e `GET /subs/{ih}?file=N` entrega WebVTT (conversão via ffmpeg; CP1252 quando o arquivo não é UTF-8). Variável `FFMPEG_PATH`. A página de teste ganhou seletor de legenda.
- `api/internal/sources`: `Provider`, modelo `Source`, `Aggregator` (paralelo, timeout por provedor, isolamento de falha e pânico, dedupe por infohash, filtro de saúde, ranking, cache por tmdb_id) e provedor `Static` (lista manual em JSON). Timeout de 5 s e TTL de 10 min são valores iniciais, a validar.
- `api/internal/sources/qbit.go`: provedor `QBit`, que usa a busca do qBittorrent (WebUI API v2) só para pesquisar. Busca por texto (título/ano do TMDB), então cada resultado é conferido contra título, ano e episódio; só entram resultados com magnet (infohash extraído do link); qualidade, codec e idioma `pt-br` são deduzidos do nome do arquivo (heurística). Os plugins de busca são escolha do operador (`QBIT_PLUGINS`, padrão `enabled`). Usa timeout próprio (15 s de coleta + folga) e é indicado como fallback dos provedores por ID. Senha só por variável de ambiente.
- `api/cmd/sources`: CLI de teste e lugar do registro manual de provedores (`buildProviders`: `SOURCES_FILE`, `QBIT_URL`, e um ponto marcado para novos provedores).
- `api/internal/subtitles`: interface `Provider` e `Chain` na ordem de preferência da seção 10.2.

**Não implementado:**
- Provedores concretos de indexadores (lista da seção 10.1) e a decisão sobre usar o Torrentio direto: ficam para decisão do responsável.
- OpenSubtitles: depende de confirmar cota, termos e plano comercial (seção 10.2) e de uma chave de API em variável de ambiente.
- Extração de legendas embutidas em MKV e HLS com áudio alternativo (seção 9): ainda sem teste com MKV.

### 10.9 Prowlarr como agregador de indexadores (29/11/2026)

**Decisão:** usar só o Prowlarr (não o Jackett). Os dois cumprem a mesma função; rodar ambos duplicaria indexadores, configuração e RAM.

**Feito e verificado localmente (Docker Desktop):**
- Serviço `prowlarr` no `docker-compose.yml` (imagem `lscr.io/linuxserver/prowlarr:latest`, versão reportada pela API: 3.1.0.5799; **fixar a versão antes de produção**). WebUI publicada só em `127.0.0.1:19696` (variável `PROWLARR_PORT`), acessível por túnel SSH; não atribuir domínio no Coolify. Config no volume `prowlarr-config`.
- **Chave de API fixa**, definida por variável de ambiente (`PROWLARR_API_KEY`, repassada ao container como `PROWLARR__AUTH__APIKEY`). O compose se recusa a subir sem ela. Teste: a API responde 200 com a chave e 401 sem ela. Local: chave gerada e gravada no `.env` (ignorado pelo git). **Na VPS, gerar outra chave** (`openssl rand -hex 16`) e cadastrá-la só nas variáveis do Coolify.
- Plugin `prowlarr` do qBittorrent (`/config/qBittorrent/nova3/engines/prowlarr.json`) apontado para `http://prowlarr:9696` com a mesma chave; o container do qBittorrent alcança o Prowlarr pela rede interna (`/ping` = 200). **Atenção:** esse arquivo fica no volume do qBittorrent. Numa VPS nova (volume vazio) a configuração precisa ser refeita.

**Pendente (ação do operador):**
- Abrir a WebUI do Prowlarr (`http://127.0.0.1:19696`) e, se pedir, definir usuário e senha de acesso.
- Cadastrar os indexadores desejados. Eles são escolha do operador; o operador responde pela adequação legal e pelos termos de cada um.
- Desativar o plugin `jackett` no qBittorrent.
- **Não verificado:** busca real passando pelo plugin `prowlarr` (ainda não há indexadores cadastrados), e se algum indexador exige FlareSolverr (proteção Cloudflare), o que adicionaria mais um container.

**Direção a avaliar (não decidida, não testada):** a api consultar o Prowlarr diretamente (API Torznab) por um novo `SourceProvider`, sem passar pelo qBittorrent. Isso daria campos estruturados (seeds, tamanho, infohash) em vez de depender do nome da release e poderia resolver parte dos links `.torrent`. O `QBit` seguiria como fallback.

## 11. Fase 3b: Experiência e interface (UX/UI)

Esta seção define o que a pessoa vê e faz. As decisões técnicas de fundo seguem a seção 2.1 (Vue 3 + TypeScript + Tailwind, Shaka Player, api em Go). Itens marcados **(proposta)** são sugestões a validar; **(a validar)** é o que depende de teste real.

### 11.1 Princípios
1. **Parecer um serviço de streaming:** fileiras de pôsteres, destaque grande no topo, detalhe com fundo (backdrop) e botão "Assistir" bem visível. Inspiração em padrões de organização (Netflix, Jellyfin); identidade visual, nome e logo próprios (não copiar marcas nem imagens de terceiros).
2. **Nada técnico na tela:** sem terminal, log, JSON, infohash, nome de release, "seeds" ou códigos de erro cruas. Tudo em português, com mensagem humana e uma ação ("Tentar de novo", "Escolher outra versão").
3. **Do pôster ao play em poucos passos:** selecionar o título e apertar "Assistir". O sistema escolhe a fonte sozinho (11.3).
4. **Controle remoto em primeiro lugar:** toda a interface operável com setas, OK e Voltar. Mouse e toque também funcionam, e o **celular** é alvo de primeira classe (11.6).
5. **Leve para TV fraca:** animações curtas, poucas camadas visuais, imagens no tamanho certo (11.7).
6. **Retomar sem pesquisar de novo:** o que a pessoa estava vendo fica salvo (11.5).

### 11.2 Telas
**A. Início**
- Destaque (hero) com um título em evidência e botões "Assistir" e "Minha lista".
- Fileiras, nesta ordem **(proposta)**: *Continuar assistindo*, *Minha lista*, *Em alta*, uma fileira por gênero (dados do TMDB).
- *Continuar assistindo* mostra a barra de progresso no pôster; para série, mostra o episódio ("T2 · E5").

**B. Busca**
- Campo de texto com teclado na tela navegável pelo controle; resultados em grade de pôsteres (filmes e séries juntos, com filtro por tipo).
- Encontrar por título traduzido ou original (comportamento do TMDB a validar com testes reais, seção 9).
- Os resultados são sempre **títulos do catálogo**, nunca lista de torrents.

**C. Detalhe do filme ou série**
- Backdrop, pôster, título, ano, duração, nota, gêneros, sinopse, elenco principal.
- Botões: "Assistir" (ou "Continuar de 42:10"), "Minha lista", "Escolher versão" (11.3).
- **Série:** seletor de temporada e **lista de episódios** da temporada (miniatura, número, título, duração, sinopse curta, barra de progresso, marca de "assistido"). O foco já abre no episódio em andamento ou no próximo não assistido.

**D. Player (tela cheia)**
- Controles simples: play/pausa, voltar/avançar 10 s **(proposta)**, barra de progresso com seek, volume, tela cheia.
- **Anterior / Próximo episódio** (só em série). No fim da temporada, "Próximo" vai ao primeiro episódio da seguinte; no primeiro episódio da série não há "Anterior" e no último não há "Próximo".
- **Próximo episódio é manual (decisão do admin, 29/11/2026):** não há reprodução automática nem contagem regressiva. O player tem um botão com ícone de seta ("Próximo ▶") sempre acessível; ao fim do episódio o vídeo para e esse botão aparece em destaque, já com o foco, e a pessoa avança apertando-o. Atalho no controle remoto a definir no protótipo (a seta para a direita normalmente faz seek, então não reaproveitar sem testar).
- Menu único "Áudio e legendas": lista de idiomas em português (sem códigos de faixa), opção "Nenhuma", ajuste de sincronia da legenda com botões de ±, tamanho da legenda.
- Estados de carregamento em linguagem simples: "Procurando a melhor versão…", "Preparando…", "Quase lá…". Se falhar: "Não conseguimos reproduzir esta versão. Tentando outra…" (fallback automático, 11.3).
- Retoma de onde parou; salva a posição a cada poucos segundos **(proposta: ~10 s, a validar)**.

**E. Configurações (simples, uma página)**
- *Reprodução:* idioma preferido do áudio (Português do Brasil / Inglês), idioma preferido da legenda, legenda automática (ligada/desligada), tamanho da legenda, qualidade preferida (Automática / Mais leve / Melhor).
- *Conta e perfil:* trocar de perfil, limpar histórico "Continuar assistindo", sair deste aparelho.
- *Administração (só o perfil admin, ver 11.12):* criar e remover perfis, redefinir senha de um perfil, ver os aparelhos conectados e **derrubar** o acesso de um aparelho ou de um perfil.
- *Sobre / Estado do sistema:* indicadores simples, tipo "Busca de fontes: funcionando", sem detalhes técnicos.
- **Fora da interface do usuário:** gerenciar indexadores (Prowlarr), chaves de API e infraestrutura. Isso fica com o operador, no Prowlarr e no Coolify (10.5 e 10.9), por túnel SSH.

### 11.3 Escolha de fonte sem o usuário ver torrents
- Ao apertar "Assistir", a api busca as fontes (seção 10.1.1), **ranqueia** por idioma preferido, qualidade, disponibilidade e risco, e tenta a melhor. Se não iniciar em tempo razoável (**a definir**), passa sozinha para a próxima.
- **Fontes bloqueadas** (`risk = blocked`, seção 10.7) nunca aparecem. **Suspeitas** pedem confirmação em linguagem clara ("Este arquivo parece incomum. Reproduzir mesmo assim?").
- **"Escolher versão" (decidido em 29/11/2026: incluir):** botão na tela do filme/série (e, na série, também no episódio) que abre a lista das versões encontradas, com rótulos amigáveis, por exemplo "1080p · Dublado · 2,1 GB · Boa disponibilidade". Sem infohash, nome de release ou contagem de seeds.
  - Cada linha mostra qualidade, idioma do áudio, tamanho e uma indicação de disponibilidade em 3 níveis (boa, média, baixa; o corte entre eles é **a definir**, derivado de seeds). Uma delas vem marcada como "Recomendada" (a que o sistema escolheria sozinho).
  - O idioma continua sendo dedução do nome da release (seção 10.7). Linhas com idioma inferido ganham a marca "provável" em vez do `*` técnico, e o idioma real só se confirma ao abrir o arquivo.
  - Fontes bloqueadas não aparecem; as suspeitas aparecem com aviso e pedem confirmação.
  - A lista vem da mesma busca do "Assistir" (já ranqueada, com cache), então abrir a lista não dispara outra busca. Se a busca ainda estiver rodando, mostrar "Procurando versões…".
  - Ao escolher uma versão, ela vira a fonte salva daquele título ou episódio (`chosen_source`, 11.5) e passa a ser usada nas próximas vezes, em vez da escolha automática. Há a opção "Voltar ao automático".
  - Em série, a escolha vale para o episódio; avaliar um "usar esta versão na temporada toda" **(proposta, a decidir)**, já que misturar dublado e legendado no meio da temporada incomoda.
  - Navegável só com o controle remoto: lista vertical, OK escolhe, Voltar fecha.
- Quando o idioma pedido não existe nas fontes encontradas, avisar de forma simples ("Não achamos versão dublada; reproduzindo em inglês com legenda em português").
- **Reaproveitar a escolha:** guardar a fonte que funcionou por título/episódio (11.5), para a próxima abertura não repetir a busca.

### 11.4 Séries: temporadas e episódios
- **Catálogo:** o TMDB traz temporadas e episódios de cada série (título, número, sinopse, duração, imagem). Cache na api.
- **Fonte de cada episódio:** a busca por série usa temporada/episódio (SxxEyy). Há dois formatos de release: episódio avulso e *pack* da temporada (vários arquivos num torrent). Para pack, escolher o arquivo certo pelo padrão SxxEyy no nome **(parsing a validar com releases reais)**.
- **Anterior/Próximo** cruza temporadas e respeita especiais/temporada 0 **(decisão: ignorar especiais por padrão; proposta)**.
- **Pré-aquecer o próximo episódio** (metadados e primeiros dados) perto do fim do atual, para o "Próximo" iniciar rápido. **A validar** o custo de banda e a RAM do streamer, que hoje tem 1 stream como referência.
- Marca de "assistido" quando a posição passa de um limite **(proposta: 90% da duração; a validar)**.

### 11.5 Persistência: o que fica salvo e onde
Fica no **PostgreSQL**, pela api (Fase 3), por perfil. Estrutura inicial **(proposta, sem dados pessoais além do login mínimo)**:

| Tabela | Conteúdo |
|---|---|
| `profiles` | perfil (nome de usuário, papel admin ou comum, hash da senha) e preferências (idioma de áudio, idioma de legenda, qualidade, legenda automática) |
| `sessions` | login persistente por aparelho: perfil, identificador do token (só o hash), apelido do aparelho, criado em, último uso, revogado em (ver 11.12) |
| `watch_progress` | perfil, tmdb_id, tipo (filme/série), temporada, episódio, posição (s), duração (s), concluído, atualizado em |
| `my_list` | perfil, tmdb_id, tipo, adicionado em |
| `chosen_source` | perfil ou global, tmdb_id (+ T/E), fonte e índice do arquivo que funcionou, última verificação, para retomar sem nova busca; se a fonte sumir ou ficar sem disponibilidade, refazer a busca sozinho |
| `subtitle_offset` | perfil, tmdb_id (+ T/E), ajuste de sincronia da legenda em ms (cumpre o que a seção 10.4 deixou para o perfil) |

- *Continuar assistindo* = `watch_progress` não concluído, mais recente primeiro; para série, o último episódio visto e o próximo.
- **Enquanto a api e o banco não existem**, o protótipo pode guardar o progresso no navegador (`localStorage`). É provisório: fica por dispositivo e a TV pode apagá-lo. O dado definitivo é o do banco.
- **Limpeza:** o cache de vídeo continua temporário (janitor, seção 3.1). Só o **progresso** e a **lista** são persistentes; nenhum filme é guardado.

### 11.6 Frontend: pontos técnicos
- Vue 3 + TypeScript + Tailwind (seção 2.1) e Shaka Player para HLS e reprodução progressiva.
- **Navegação espacial (D-pad):** foco visível e sempre previsível; memória do último item focado ao voltar. Avaliar entre implementação própria e biblioteca **(decisão no protótipo A, 11.8)**; não confirmei nenhuma biblioteca específica para Vue.
- **Compatibilidade (decisão de 29/11/2026):** não há um modelo de TV específico; o alvo é uma **Smart TV genérica** e o **celular**. Sem modelo definido, o navegador da TV é desconhecido: build com alvo conservador (JS e CSS sem recursos recentes, ou com fallback) e teste no aparelho real desde o primeiro protótipo, pois navegadores de TV costumam ser mais antigos e limitados. O que o protótipo A medir na TV do admin vira a referência (registrar modelo e navegador aqui quando testado).
- **Responsividade (TV e celular):** uma só interface com dois modos.
  - *TV* (telas ~1280×720 e 1920×1080): foco por D-pad, texto grande, margens de segurança, sem depender de mouse.
  - *Celular* (retrato e paisagem): toque, grades com menos colunas, botões grandes, o menu do player visível por toque, teclado nativo na busca e no login.
  - O modo é escolhido pelo tamanho da tela e pela presença de toque, mas o D-pad funciona em qualquer tamanho. Testar nos dois desde o protótipo A.
- **Imagens:** pôsteres e backdrops do TMDB em tamanhos adequados (não carregar a imagem maior em tudo), com placeholders enquanto carregam.
- O frontend fala só com a api (`/api/*`) e com o streamer por URL assinada (seção 3.1); nunca com o Prowlarr nem com o qBittorrent.

### 11.7 Design visual
- Tema escuro, texto grande e legível a distância de sofá **(proposta: tamanhos a validar na TV)**, margens de segurança nas bordas (TVs cortam as bordas), foco com realce claro (anel/zoom leve).
- Pôsteres em proporção 2:3, backdrops 16:9, cartões com rótulo de progresso.
- Animações curtas e só onde ajudam (foco, troca de tela). Skeletons em vez de spinners soltos.
- **Identidade (decisão de 29/11/2026):** nome Pirateflix, **sem logo**: a marca é só o nome em texto (tipografia), no topo e na tela de login. Paleta **escura, escolhida por mim (proposta)**, em variáveis CSS para trocar depois sem refazer telas:

| Papel | Cor | Uso |
|---|---|---|
| Fundo | `#0B0C10` | páginas |
| Superfície | `#14161D` | cartões, painéis |
| Superfície elevada | `#1C1F29` | menus, modais |
| Texto | `#ECEEF3` | texto principal |
| Texto suave | `#9AA1B2` | secundário |
| Destaque | `#F2A33A` (âmbar) | botão "Assistir", progresso, seleção |
| Texto sobre o destaque | `#1A1204` | rótulo dos botões âmbar |
| Anel de foco | `#FFD27A` | foco do D-pad (claro e espesso) |
| Sucesso | `#3DD68C` | assistido, "funcionando" |
| Erro | `#E5484D` | falhas |

  Os contrastes não foram medidos; **conferir (texto sobre fundo e sobre o âmbar) antes de fechar** e olhar na TV real, pois o brilho e a cor variam por aparelho. O nome foi escolhido pelo admin; a semelhança com marcas de terceiros é responsabilidade dele.
- **Atribuição do TMDB:** o uso da API exige crédito ao TMDB; **conferir o texto e o logo exigidos nos termos vigentes** antes de publicar.

### 11.8 Etapas de execução (ordem proposta)
- **A. Protótipo navegável** (dados do TMDB ou de exemplo): Início, Detalhe, Série com episódios, Player com Anterior/Próximo, Configurações. Foco total no D-pad e no visual; **validar na Smart TV**. Aqui se decide a navegação espacial e o visual final.
- **B. api e banco (Fase 3):** PostgreSQL com migrations, perfis, `watch_progress`, `my_list`, `chosen_source`, preferências; endpoints do catálogo TMDB com cache (filmes, séries, temporadas, episódios); endpoint "reproduzir" que escolhe a fonte (11.3) e devolve a URL assinada.
- **C. Integração do player:** streamer, legendas e faixas de áudio nomeadas em português, Anterior/Próximo, retomar, próximo automático.
- **D. Configurações** ligadas ao banco.
- **E. Polimento:** estados vazios e de erro, textos, acessibilidade básica, desempenho na TV, testes ponta a ponta (incluindo série com pack de temporada).
- **Dependência crítica:** reprodução confiável de MKV na TV (remux para MP4/HLS, seções 3.1 e 10.6) e HLS com áudio alternativo para trocar de faixa (seção 9). Sem isso, parte dos títulos não toca na TV, mesmo com a interface pronta.
- **Dependências externas:** chave da API do TMDB (do operador, por variável de ambiente, nunca no repositório) e indexadores cadastrados no Prowlarr (10.9).

### 11.9 Critérios de aceite de UX (propostas; valores a validar)
- Do Início até o vídeo tocando: no máximo 3 acionamentos do controle (selecionar título, "Assistir"; "Continuar" abre direto).
- Qualquer tela alcançável e operável só com setas, OK e Voltar.
- Login uma única vez por aparelho; nas aberturas seguintes entra direto, sem pedir senha (11.12).
- Nenhum texto técnico visível em nenhuma tela, nem em erros.
- "Continuar assistindo" retoma no ponto salvo, sem nova busca de fonte quando a escolhida anterior ainda funciona.
- Série: troca de temporada, escolha de episódio e Anterior/Próximo funcionando, inclusive na virada de temporada.
- As metas de reprodução já existentes (primeiro frame, seek, RAM; seção 6) continuam valendo.

### 11.10 Decisões em aberto
**Decididas em 29/11/2026:**
- **Nome do produto:** Pirateflix.
- **Perfis:** a primeira versão tem só o perfil admin; **múltiplos perfis vêm depois**, criados pelo admin na aba de configurações (11.12).
- **Administração:** o admin gerencia perfis e acessos dentro do app (aba de configurações). Indexadores e infraestrutura seguem no Prowlarr e no Coolify (10.9).
- **Próximo episódio:** só manual, por botão com seta; sem reprodução automática.
- **Login:** uma única vez por aparelho, com usuário e senha, e fica salvo. Só cai se o admin derrubar o acesso nas configurações (11.12). Isso substitui a ideia de pareamento por celular.

**Decididas em 29/11/2026 (sessão de execução):**
- **Atalho do "Próximo":** só o botão na tela (com seta), sem tecla de atalho nem tecla de mídia da TV. A seta para a direita continua sendo seek.
- **Escolha de versão em série:** vale **para a temporada toda, sempre** (não há escolha por episódio). Em filme, vale para o filme. "Voltar ao automático" remove a escolha da temporada (ou do filme).
- **Chave do TMDB:** o admin já cadastrou `TMDB_API_KEY` no `.env` (nunca imprimir o valor).

**Ainda em aberto:** nada neste momento (ver a seção 12 para os pontos que dependem de validação).

(Decididas em 29/11/2026: TV genérica e celular com interface responsiva; paleta escura minha, sem logo; cada perfil com usuário e senha criados pelo admin.)

(Decidido em 29/11/2026: **"Escolher versão" entra**, seção 11.3.)

### 11.11 Riscos conhecidos que afetam a experiência
- MKV e áudio/legenda: pode haver títulos que não tocam na TV até existir o remux/HLS.
- Legenda embutida só sai depois de baixar o arquivo inteiro (seção 10.8): a interface precisa de um estado "Preparando legenda…" e preferir legenda externa quando houver (OpenSubtitles, seção 10.2, ainda pendente).
- Séries sem fonte dublada ou sem pack da temporada: tratar com mensagem clara e fallback de idioma.
- O primeiro play a frio pode demorar (metadados 1 a 5 s e partida de ~6 s no spike; um caso isolado de 12,4 s): o texto de carregamento precisa mostrar progresso.
- Conteúdo adulto pode aparecer em buscas genéricas (seção 10.8); sem filtro, isso quebra a proposta de interface familiar. Fica como item da busca.


### 11.12 Autenticação e administração (decisões de 29/11/2026)

**Requisito do admin:** o usuário entra **uma única vez** com usuário e senha e o acesso **fica salvo** nas próximas aberturas. Só deixa de valer se o admin derrubar manualmente, na aba de configurações.

**Como atender (proposta; a validar na implementação):**
- **Login persistente por aparelho:** ao entrar, a api cria uma linha em `sessions` e entrega ao navegador um token aleatório e longo, **sem expiração por tempo**. No servidor guarda-se só o **hash** do token. O navegador o mantém em cookie `HttpOnly`, `Secure` e `SameSite` (só via HTTPS, seção 3.1) ou, se a TV não suportar cookies, em armazenamento local. Qualquer aparelho novo precisa fazer o login de novo.
- **Derrubar acesso (admin):** em Configurações → Administração, lista de aparelhos conectados (apelido do aparelho, perfil, último uso) com botão "Derrubar". Também "derrubar todos os aparelhos" de um perfil, e excluir o perfil. A revogação vale na hora: a api checa a sessão a cada requisição.
- **URL de stream assinada (seção 3.1):** continua com validade curta. O frontend pede uma nova à api enquanto a sessão estiver ativa; sessão derrubada não consegue mais pedir URLs.
- **Senhas:** guardadas com hash lento (argon2id ou bcrypt, a escolher). Limite de tentativas de login (por IP e por usuário) com espera crescente. Senha inicial de um perfil definida pelo admin; o perfil pode trocá-la **(proposta)**.
- **Sem dados pessoais além do mínimo:** o login é um nome de usuário livre, sem e-mail, CPF ou telefone.
- **Primeiro admin:** criado na primeira inicialização, por variável de ambiente ou comando do operador (a definir; nunca com senha fixa no repositório).

**Confirmado em 29/11/2026:** cada perfil tem seu próprio usuário e senha, configurados pelo admin na página de configurações/admin. Cada pessoa entra uma vez por aparelho com o seu login; o histórico, a lista e as preferências são por perfil. Não há "quem está assistindo?" dentro de uma conta única.

**Riscos:**
- Sessão sem expiração é conveniente, mas se o aparelho for perdido ou emprestado o acesso continua até o admin derrubar. Por isso a lista de aparelhos e o botão "Derrubar" são requisito, e não um extra.
- **A validar na TV:** se o navegador da Smart TV preserva cookie ou armazenamento local entre reinícios. Se ele apagar, o usuário terá que entrar de novo, mesmo sem ninguém derrubar.
- Digitar senha com o controle remoto é lento. Como é feito uma vez por aparelho, aceito; o teclado na tela precisa ser bom (protótipo A).

**Impacto nas fases:** entra na Fase 3 (api e banco), antes da integração do player (etapa C de 11.8), porque o progresso e a lista dependem do perfil logado. O protótipo A pode usar um perfil fixo de teste.

## 12. Execução das etapas A a E: arquitetura e contrato da API (29/11/2026)

### 12.1 Decisões de implementação (desvios do 2.1, por falta de Go local e para ter menos dependências)
- **api em Go com a biblioteca padrão** (`net/http`, roteamento do Go 1.22+, como o devserver) em vez de chi; **pgx v5** para o PostgreSQL com SQL escrito à mão (sem sqlc); **migrations em SQL embutidas** com um executor mínimo próprio (sem goose); senhas com **argon2id** (`golang.org/x/crypto`). Motivo: não há toolchain Go no PC do admin (tudo compila pelo Docker), então geradores de código ficariam sem rodar. Dá para trocar depois.
- **Frontend** em `web/`: Vue 3 + TypeScript + **Tailwind 3.4** (a v4 usa CSS moderno que TVs antigas podem não entender) + Vite + `@vitejs/plugin-legacy`. Navegação espacial **implementada por nós** (sem biblioteca). Player: `<video>` nativo para reprodução direta; Shaka Player só entra com HLS (etapa de remux, ainda inexistente).
- **Proxy:** serviço `web` (nginx) serve o frontend estático e roteia `/api/` → `api`, `/stream/` e `/subs/` → `streamer`. O HTTPS fica com o proxy do Coolify (domínio atribuído só ao `web`). `/api/*` do streamer continua interno (o nginx não o roteia).
- **URL assinada:** o **streamer** valida `?exp=<unix>&sig=<hex>` em `/stream/{ih}` e `/subs/{ih}` quando `STREAM_SECRET` está definido; `sig = hex(HMAC-SHA256(STREAM_SECRET, caminho + "|" + file + "|" + exp))`, onde `caminho` é `/stream/<ih>` ou `/subs/<ih>` (`track` e `offset_ms` não entram na assinatura). Validade padrão 4 h (`STREAM_URL_TTL_MIN`), renovada pela api a cada `GET /api/play/{id}`; o cliente pede de novo e retoma de `currentTime` se o vídeo falhar por expiração.
- **Primeiro admin:** variáveis `ADMIN_USER` e `ADMIN_PASSWORD` (esta obrigatória no compose) criam o perfil admin na primeira inicialização, se não houver nenhum perfil.

### 12.2 Contrato HTTP da api (JSON, UTF-8; tudo sob `/api`)
Autenticação: cookie `pf_session` (HttpOnly, SameSite=Lax, `Secure` quando `X-Forwarded-Proto=https`) **ou** `Authorization: Bearer <token>` (o cliente guarda o token em `localStorage` como reserva se a TV não mantiver cookies). Erro: `{"error":"codigo","message":"texto humano em português"}` com o status HTTP adequado. Sem sessão válida: `401 {"error":"unauthorized"}`.

**Tipos**
- `Profile` = `{id, username, is_admin, prefs}`; `prefs` = `{audio_lang:"pt-br"|"en", subtitle_lang:"pt-br"|"en", auto_subtitle:bool, subtitle_size:"small"|"medium"|"large", quality:"auto"|"light"|"best"}` (padrão: pt-br, pt-br, true, medium, auto).
- `Item` = `{id:int (tmdb), type:"movie"|"tv", title, year:int|null, poster:string|null, backdrop:string|null, overview, rating:number|null}`. `poster`/`backdrop` são caminhos do TMDB (ex. `/abc.jpg`); o cliente monta `https://image.tmdb.org/t/p/{w185|w342|w500|w780|w1280}{caminho}`.

**Autenticação e conta**
- `POST /api/auth/login` `{username, password, device_name}` → `{token, profile}`. `401 invalid_credentials`; `429 too_many_attempts` com `retry_after_sec`.
- `POST /api/auth/logout` → 204 (revoga a sessão atual).
- `GET /api/me` → `{profile, session:{id, device_name}}`. `PATCH /api/me` `{prefs:{...parcial}}` → `Profile`. `PUT /api/me/password` `{current, new}` → 204 (derruba as outras sessões do perfil).

**Administração (só admin; senão 403)**
- `GET /api/admin/profiles` → `[{id, username, is_admin, created_at, devices:int}]`; `POST` `{username, password, is_admin?}` → perfil; `DELETE /api/admin/profiles/{id}` (não pode excluir a si mesmo nem o último admin); `PUT /api/admin/profiles/{id}/password` `{password}` (derruba as sessões do perfil).
- `GET /api/admin/sessions` → `[{id, profile_id, username, device_name, created_at, last_used_at, current:bool}]`; `DELETE /api/admin/sessions/{id}` → 204 (derruba, vale na hora); `DELETE /api/admin/profiles/{id}/sessions` → 204 (todos os aparelhos do perfil).

**Catálogo (TMDB, `language=pt-BR` com fallback em inglês; cache em memória; a chave nunca sai da api)**
- `GET /api/catalog/home` → `{hero:Item, rows:[{id, title, items:Item[]}]}` (linhas: "Em alta", "Filmes populares", "Séries populares", mais uma por gênero).
- `GET /api/catalog/search?q=&type=all|movie|tv` → `{items:Item[]}` (filmes e séries; nunca torrents).
- `GET /api/catalog/{movie|tv}/{id}` → `Item` + `{original_title, runtime_min, genres:string[], cast:[{name, character}], seasons:[{number, name, episode_count}]}` (`seasons` só em série; temporada 0/especiais ignorada).
- `GET /api/catalog/tv/{id}/season/{n}` → `{number, name, episodes:[{number, name, overview, still:string|null, runtime_min, air_date}]}`.

**Minha lista e progresso (por perfil)**
- `GET /api/list` → `{items:Item[]}`; `PUT /api/list/{movie|tv}/{id}` → 204; `DELETE` idem → 204.
- `PUT /api/progress` `{id, type, season?, episode?, position_sec, duration_sec}` → 204 (concluído quando `position/duration ≥ 0,9`).
- `GET /api/progress/continue` → `{items:[{item:Item, season?, episode?, episode_name?, position_sec, duration_sec, updated_at}]}` (mais recente primeiro; título concluído sai da lista; série concluída aponta para o próximo episódio com posição 0, se existir).
- `GET /api/progress/{movie|tv}/{id}` → `{entries:[{season, episode, position_sec, duration_sec, completed}]}`.
- `DELETE /api/progress` → 204 (limpa o histórico); `DELETE /api/progress/{movie|tv}/{id}` → 204 (tira só aquele título).

**Versões e reprodução**
- `GET /api/play/versions?type=movie|tv&id=&season=&episode=` → `{chosen_id:string|null, versions:[{id, quality:"480p"|"720p"|"1080p"|"2160p"|"", audio:"pt-br"|"en"|"multi"|"unknown", audio_probable:bool, size_bytes, availability:"good"|"medium"|"low", recommended:bool, warning:"unusual"|null}]}`. Síncrono (a busca pode levar ~15 s; depois vem do cache). `id` é opaco para o cliente. Fontes `blocked` nunca aparecem; `warning:"unusual"` = suspeita. Cortes de disponibilidade (proposta, a validar): good ≥ 10 seeds, medium 3 a 9, low 1 a 2.
- `PUT /api/play/chosen` `{type, id, season?, source_id}` → 204 (vale para o filme ou para a **temporada toda**); `DELETE /api/play/chosen?type=&id=&season=` → 204 (volta ao automático).
- `POST /api/play` `{type, id, season?, episode?, source_id?, confirm_suspect?:bool}` → `202 {play_id}`. Escolhe a fonte (`source_id` > escolha salva > ranking por preferências do perfil), adiciona no streamer, seleciona o arquivo (em pack, pelo padrão SxxEyy) e tenta a próxima fonte (até 3) se falhar.
- `GET /api/play/{play_id}` → `{status:"searching"|"connecting"|"preparing"|"ready"|"needs_confirmation"|"failed", message:string, notice:string|null}` e, quando `ready`: `{stream_url, expires_at, version_id, position_sec, duration_sec, audio_label, subtitle_tracks:[{id, label, lang, source:"file"|"embedded", ready:bool, progress_pct:int, url:string|null}], default_subtitle_id:string|null}`. `message` é sempre texto humano ("Procurando a melhor versão…", "Preparando…", "Quase lá…", "Tentando outra versão…"). `needs_confirmation` = só havia fonte suspeita: o cliente pergunta e repete o `POST` com `confirm_suspect:true`. `failed` traz `message` humana e nunca detalhes técnicos. Cada GET renova a assinatura das URLs. `url` das legendas fica nulo até `ready`. `default_subtitle_id` já aplica as preferências e a regra automática da seção 10.8 (áudio real do arquivo).
- `POST /api/play/{play_id}/subtitles/{track_id}/prepare` → 202 (extrai a legenda embutida; baixa o arquivo todo, seção 10.8); o progresso aparece em `subtitle_tracks[].progress_pct`.
- `DELETE /api/play/{play_id}` → 204 (encerra o trabalho; o cache do streamer segue a limpeza por ociosidade).
- `GET|PUT /api/play/subtitle-offset?type=&id=&season=&episode=` (PUT com `{offset_ms}`) → `{offset_ms}`.
- Mídia: `stream_url` é relativa à origem (`/stream/<ih>?file=N&exp=..&sig=..`); legendas `/subs/<ih>?file=N[&track=S]&exp=..&sig=..`, e o cliente acrescenta `&offset_ms=±N`.

**Estado**
- `GET /api/status` (logado) → `{search:"ok"|"down", streaming:"ok"|"down", database:"ok"}`; `GET /healthz` (público) → 200 `ok`.

### 12.3 Backend: o que foi escrito e o que não foi verificado (29/11/2026)

**Estado:** o código do backend (etapas B, C e D) foi ESCRITO, mas **nada foi compilado, testado nem executado** (não há Go na máquina; só o Docker compila). Tudo abaixo é "escrito", não "verificado".

**Arquivos principais**
- `api/cmd/api/main.go`: sobe o serviço (config, banco, migrations, primeiro admin, provedores, catálogo, play, HTTP com encerramento limpo).
- `api/internal/config`: variáveis de ambiente (só os nomes aparecem em erros). `STREAM_SECRET` com menos de 16 caracteres é recusada.
- `api/internal/db`: pool pgx, migrations SQL embutidas (`migrations/001_init.sql`) com executor mínimo (controle em `schema_migrations`, trava de sessão do Postgres) e `store.go` com todo o SQL parametrizado. Tabelas: `profiles`, `sessions` (hash SHA-256 do token, `revoked_at`), `watch_progress`, `my_list`, `chosen_source` (escopo filme = temporada 0, ou a temporada inteira), `subtitle_offset`.
- `api/internal/auth`: argon2id (32 MiB, 2 passadas, 2 threads; parâmetros gravados no hash), token de 32 bytes, limite de tentativas com espera crescente por IP (20 grátis) e por usuário (5 grátis), base 2 s dobrando até 15 min, esquecidas após 30 min sem falha.
- `api/internal/streamurl`: assinatura HMAC conforme 12.1. O streamer tem a cópia do algoritmo em `streamer/auth.go` (ligada em `handleStream` e `handleSubs`; o ffprobe/ffmpeg internos passam pelo cabeçalho `X-P4-Verify`, só em `/stream`; sem `STREAM_SECRET` o streamer segue em modo dev, com aviso no log).
- `api/internal/catalog`: cliente TMDB (pt-BR com fallback en-US para título, sinopse e imagens; cache em memória com TTL: início 30 min, busca 10 min, detalhe 12 h, temporada 6 h; aceita chave v3 ou token v4; erros de rede reescritos para a chave não vazar).
- `api/internal/play`: ranking (`rank.go`), seleção de arquivo SxxEyy (`files.go`), legenda automática portada do `sublogic.js` (`subs.go`), cliente do streamer (`streamer.go`) e orquestração dos jobs em memória (`service.go`).
- `api/internal/httpapi`: rotas e handlers do contrato 12.2 (`server.go`, `account.go`, `library.go`, `playapi.go`).
- `api/Dockerfile` (compila `api`, `sources` e `devserver`; ENTRYPOINT é o `api`), `docker-compose.yml` (serviços `postgres`, `api`, `web`; `STREAM_SECRET` no streamer; `sources` ganhou `entrypoint:` próprio) e `.env.example`.
- Testes (não executados): `streamer/auth_test.go`, `api/internal/{streamurl,auth,db,play,httpapi}/*_test.go`.

**Decisões tomadas (onde o plano deixava em aberto)**
- `source_id`/`version_id`/`chosen_id` = HMAC(`STREAM_SECRET`, infohash) truncado em 24 hex: opaco, sem tabela; o servidor resolve procurando na lista (cache do agregador, 10 min). O infohash só existe no servidor.
- Busca por série: consulta o episódio (SxxEyy) E a temporada (pack) em paralelo. A lista de versões de uma série mostra só packs quando existirem (a escolha vale para a temporada toda); o "Assistir" automático considera os dois.
- Título da busca: o original (se tiver alfabeto latino) com o título em português como alternativo; `AudioHint` = idioma de áudio do perfil (pt-br acrescenta "dublado"). Sem nenhuma fonte no idioma preferido, repete a busca sem "dublado" e avisa em `notice`.
- Ranking por perfil: risco, depois idioma de áudio, depois disponibilidade mínima (< 3 seeds vai para trás), depois qualidade (`auto` = 1080p, 720p, 2160p, 480p; `best` = maior resolução e arquivo maior; `light` = 720p, 480p, 1080p, 2160p e arquivo menor), seeds, tamanho. Cortes de disponibilidade como na proposta de 12.2 (boa >= 10, média 3 a 9, baixa 1 a 2).
- `chosen_source` só é gravada por escolha explícita (`PUT /api/play/chosen`); o "Assistir" automático NÃO grava a fonte que funcionou (senão "voltar ao automático" perderia o sentido). A escolha salva é usada sem nova busca; se falhar, o job busca e tenta as demais (até 3 no total).
- Legenda automática: regra do `sublogic.js` generalizada pelo idioma de legenda do perfil (com `pt` é idêntica). O job espera até 20 s o ffprobe do streamer terminar para usar o áudio REAL do arquivo; se não terminar, cai no idioma deduzido do nome.
- Sessão: sem expiração por tempo; conferida no banco a cada requisição; cookie `pf_session` persistente (~10 anos) e/ou `Authorization: Bearer`. Trocar a própria senha derruba as outras sessões do perfil.
- IP do cliente no limite de login: `X-Forwarded-For` contado da direita (`TRUSTED_PROXY_HOPS`, padrão 2 = proxy do Coolify + nginx). Se a cadeia real for outra, ajustar, senão o limite por IP fica global ou falsificável. Nenhum IP é registrado em log.
- Resposta de `GET /api/play/{id}` acrescenta `expires_at_unix` (além de `expires_at` em RFC 3339) e o `lang` das legendas é o código curto (`pt`, `en`...). Ids de perfil e sessão são números.

**Pontos de atenção / riscos**
- Compilação nunca tentada: erros de tipo ou de import são prováveis na primeira execução do `docker compose build api`.
- O compose agora EXIGE `POSTGRES_PASSWORD`, `STREAM_SECRET` e `ADMIN_PASSWORD` (a interpolação falha em qualquer comando `docker compose`, mesmo para outro serviço). O `.env` local precisa receber esses valores.
- `devserver` não assina URLs: com `STREAM_SECRET` no streamer, `/stream` e `/subs` respondem 403 por ele. Para usá-lo, o streamer precisa rodar sem a chave.
- O nginx do serviço `web` NÃO pode reescrever o caminho de `/stream/` e `/subs/` (a assinatura inclui o caminho) e deve repassar `X-Forwarded-For` e `X-Forwarded-Proto`.
- O bloqueio de login por usuário permite que alguém, sabendo o nome, mantenha o admin bloqueado por até 15 min por rodada (custo da espera crescente).
- Jobs de reprodução ficam só em memória: reiniciar a api perde os jobs em andamento (o cliente recebe 404 e recomeça).
- Parsing de SxxEyy em packs e a heurística de idioma/qualidade precisam ser conferidos com releases reais; o "tempo razoável" por tentativa (80 s metadados, 70 s verificação, 3 tentativas) é ponto de partida.
- O streamer descarta o torrent quando o cliente do `/api/add` desiste; dois perfis tocando o mesmo infohash ao mesmo tempo compartilham a sessão do streamer, e um `drop` de tentativa falha do primeiro pode derrubar o do segundo.

### 12.4 Frontend: o que foi escrito e o que não foi verificado

**Estado (29/11/2026):** o frontend das etapas A, C e D está escrito em `web/`, mas **nada foi instalado, compilado, testado nem aberto em navegador ou TV**. Tudo abaixo é código escrito "às cegas"; a primeira rodada de `npm install`, `npm run build` (inclui `vue-tsc`) e `npm test` pode apontar erros de tipo ou de teste.

**Estrutura de `web/`**
- `package.json`, `vite.config.ts` (proxy de `/api`, `/stream` e `/subs` para `127.0.0.1:18000`, `host: true`, `@vitejs/plugin-legacy` com alvo conservador), `tailwind.config.js` (Tailwind 3.4, `aspectRatio` desligado), `tsconfig.json`, `vitest.config.ts`, `Dockerfile` (node:22-alpine, depois nginx:alpine), `nginx.conf`, `.dockerignore`, `README.md`. `npm run dev` roda em modo demonstração (`.env.development` com `VITE_MOCK=1`); `npm run dev:stack` fala com a stack real.
- `src/nav/`: navegação espacial própria. `geometry.ts` (escolha do próximo elemento e cálculo de rolagem, funções puras), `keys.ts` (setas, OK, Voltar, incluindo keyCodes de TV), `manager.ts` (registro por atributos, foco, memória por tela, rolagem, regiões, armadilha de foco e pilha de "Voltar"), `vue.ts` (composables para modais).
- `src/data/`: `source.ts` (interface única), `http.ts` (contrato da 12.2), `mock.ts` + `mockData.ts` + `mockArt.ts` (30 títulos fictícios, imagens SVG geradas, login de teste), `index.ts` (escolhe mock por `VITE_MOCK=1` ou `?mock=1`).
- `src/views/` (Login, Início, Busca, Detalhe, Player, Configurações), `src/components/` (cartões, fileiras, teclado na tela, modais, seletor de versão, menu do player, painel de administração), `src/util/` (formatadores, episódios, imagens, aparelho, storage), `src/stores/` (sessão, avisos, estado da busca).
- Testes (Vitest, só lógica pura, não executados): `nav/nav.test.ts`, `util/format.test.ts`, `util/episodes.test.ts`.

**Decisões de navegação espacial**
- Elementos focáveis levam `data-focusable`; grupos levam `data-nav-region`. Dentro do grupo vale a geometria (`getBoundingClientRect`); `data-nav-axis` limita o eixo interno (fileira = horizontal, lista de episódios = vertical) e `data-nav-exit` diz em que direções se pode sair do grupo (padrão: só para cima e para baixo, então as setas laterais nunca "fogem" de uma fileira).
- A escolha usa distância entre as bordas voltadas uma para a outra mais penalidade por desalinhamento; empate vale a ordem do DOM.
- Foco visível: anel de 4 px `#FFD27A` (box-shadow sem desfoque) e zoom de 4%; some com mouse/toque (`pointer-mode`) e volta ao usar setas.
- Memória do último foco por tela (`data-focus-id`, chave = rota): vale ao voltar (popstate), é descartada em navegação nova. O menu superior não entra na memória. Grupos com `data-nav-remember` (temporadas, episódios) devolvem o foco ao último item ao reentrar.
- Rolagem: mantém o item focado dentro de uma margem de 5% da janela (ou do contêiner `data-scroll-x`/`data-scroll-y`); `data-scroll-block` mantém o título da fileira junto; `data-scroll-top` rola ao topo.
- Modais: armadilha de foco (pilha), devolvem o foco a quem abriu; "Voltar" é uma pilha de tratadores (modal fecha primeiro; sem nada a fechar, volta uma tela).
- Teclado: OK dispara `click()` no elemento focado; campos de texto nativos só usam setas laterais nas bordas do texto. Em TV/computador os campos são "de mentira" (div) alimentados pelo teclado na tela (e pelo teclado físico); em celular/tablet usa-se `<input>` nativo.
- Player: com controles escondidos, setas esquerda/direita fazem seek de 10 s, cima/baixo e OK mostram os controles; com controles visíveis as setas andam entre os botões e a barra de posição trata esquerda/direita como seek. O volume só é ajustado depois de OK (para não prender o foco). "Próximo episódio" é só o botão com seta (sem atalho, sem automático); ao fim do episódio ele fica em destaque e recebe o foco.
- Legendas: `<track>` em modo `hidden`; os cues WebVTT são desenhados por um elemento da interface (tamanho e fundo controlados, sem depender de `::cue`).

**Suposições sobre o contrato (a conferir com o backend)**
- `offset_ms` positivo atrasa a legenda (passo de 250 ms; o cliente só acrescenta `&offset_ms=` quando é diferente de zero).
- `season`/`episode` são omitidos em filme; `PUT /api/progress` de filme sem esses campos.
- Em `needs_confirmation` o cliente repete o `POST /api/play` com os mesmos campos e `confirm_suspect:true`.
- `expires_at` é lido como texto ou número, mas não é usado: a renovação acontece só quando o `<video>` dá erro (consulta `GET /api/play/{id}` de novo e retoma de `currentTime`).
- Anterior/Próximo usa `seasons[].episode_count` (episódios 1..N) e refina a temporada atual com a lista real de episódios; temporadas vizinhas assumem numeração contígua.

**Pontos a validar na TV**
- Se o navegador da TV mantém cookie ou `localStorage` entre reinícios (login uma vez por aparelho).
- Códigos das teclas Voltar/Play/Pause do controle real; se Backspace (8) chega como "Voltar" em campos de texto.
- Desempenho (rolagem e foco), legibilidade (tamanhos em rem: 16 px base no celular, 20 px a partir de 1200 px, 28 px a partir de 1800 px), margens de segurança (5%) e contraste.
- Tela cheia (a API pode não existir na TV; o botão some se não houver), rolagem horizontal com setas, teclado na tela com o controle.
- Reprodução do MP4/legenda pelo `<video>` e recuperação de erro por URL expirada.
- Texto/logo de atribuição do TMDB (há um `TODO` em `SettingsView.vue`).

### 12.5 Verificação (29/11/2026, Chrome no PC, stack no Docker Desktop)

**Passou:**
- **api (Go):** `go build`, `go vet` e `go test` sem erros (módulos auth, db, httpapi, play, sources, streamurl); o `go.sum` foi gerado em `api/`. **streamer:** build, vet e testes ok (inclui a validação HMAC).
- **web:** `vue-tsc` limpo após 1 correção (`isArrow` virou type guard), 45 testes Vitest ok, `vite build` ok (bundle moderno ~73 KB gzip + legado ~76 KB e polyfills ~41 KB).
- **Stack real** (`postgres`, `api`, `web`, `streamer`, `qbittorrent`): sobe, migration aplicada, admin criado por `ADMIN_USER`/`ADMIN_PASSWORD`. No navegador: login, Início com catálogo real do TMDB, busca ("Sintel" achou o filme), detalhe de série com temporada e episódios, "Escolher versão" (3 versões reais com rótulos amigáveis e "Recomendada"), Configurações com administração (aparelhos conectados, "Derrubar") e estado do sistema.
- **Reprodução ponta a ponta (Sintel, MKV H.264/AAC, versão automática):** `POST /api/play` → estados "Preparando…"/"Quase lá…" → pronto com aviso "Não achamos versão dublada em português; reproduzindo em inglês com legenda em português"; o `<video>` tocou com URL assinada (206 pelo nginx) e a legenda embutida em português foi extraída automaticamente (progresso visível). Tempo do clique em "Assistir" até o vídeo andar: ~20 s numa partida a frio (amostra única; acima da meta de ~10 s para o primeiro frame, a investigar: metadados, verificação do arquivo e ffprobe).

**Bug achado e corrigido:** no computador, clicar num campo de texto do login pulava o foco para o teclado na tela e nada era digitado. Agora o computador com mouse usa campo nativo (`(hover: hover) and (pointer: fine)`), e no campo do teclado na tela só o OK do controle (click sintético, `detail === 0`) leva ao teclado. Também descoberto: `npm run dev` abre em modo demonstração (dados fictícios); a stack real é `npm run dev:stack` ou `http://127.0.0.1:18000`.

**Não verificado:** Smart TV e celular reais (D-pad, cookie/localStorage entre reinícios, códigos de tecla, desempenho, tela cheia); troca de legenda e ajuste de sincronia no player; Anterior/Próximo em série com reprodução real; reprodução de episódio de série (pack SxxEyy); tela de versões com aviso "incomum"; criar/remover perfil e senha; derrubar aparelho na prática; limite de login por tentativas; escolha de versão por temporada; renovação de URL expirada; testes com vários streams e na VPS; MKV em navegador de TV (o Chrome do PC toca MKV, a TV pode não tocar: depende do remux/HLS, ainda inexistente).
**Observação:** o `devserver` não assina URLs e não funciona mais com `STREAM_SECRET` no streamer.

### 12.6 Prowlarr direto, scripts em `tools/` e levar a configuração para a VPS (29/11/2026)

**Causa do "achou mas não rodou" (Mr. Robot):** (1) `QBIT_PLUGINS=all` no `.env` incluía plugins desativados (o `jackett` só devolvia uma linha de erro); (2) para série, a categoria `tv` do qBittorrent devolvia 0 resultados dos plugins nativos, e o plugin `prowlarr` do qBittorrent entrega **links `.torrent` (http), não magnets**, que o provedor `QBit` descarta (limitação de 10.4). Já a API do Prowlarr devolve `infoHash` e `magnetUrl` estruturados (teste: 14 resultados de "Mr Robot S01E01", todos com infohash).

**Correção:** novo provedor `api/internal/sources/prowlarr.go` (`Prowlarr`: `GET /api/v1/search`, cabeçalho `X-Api-Key`, categorias 5000/2000, mesma conferência de título/ano/episódio do `QBit`, chave nunca em log nem em erro; 3 testes). Registrado em `registry` quando `PROWLARR_URL` (padrão `http://prowlarr:9696` no compose) e `PROWLARR_API_KEY` existem. **Roda em paralelo com o `QBit`** (as fontes repetidas se unem pelo infohash); sem a chave, é ignorado. `QBIT_PLUGINS` no `.env` foi trocado de `all` para vazio (= só os plugins ativados). Recomendação: **desativar o plugin `prowlarr` dentro do qBittorrent** (redundante).
**Verificado no navegador (Chrome, stack real):** Mr. Robot T1·E1 listou 7 versões e tocou.

**Indexadores do Prowlarr (script `tools/prowlarr-setup.ps1`, testa cada um):** passaram YTS, The Pirate Bay e Nyaa.si. Falharam: EZTV e LimeTorrents (DNS não resolve no container), 1337x (bloqueio Cloudflare; exigiria FlareSolverr, mais um container), Internet Archive e KickassTorrents (falha no teste, motivo não investigado). Indisponíveis no catálogo público do Prowlarr: TorrentGalaxy, TorLock, MagnetDL, TokyoTosho, Torrents.csv. O resultado depende da rede/DNS do operador e muda com o tempo.

**Scripts guardados em `tools/`:**
- `prowlarr-setup.ps1`: cadastra e testa os indexadores públicos (idempotente; `-Url`, `-ApiKey`, `-Indexers`); não imprime a chave.
- `export-volumes.ps1`: exporta `prowlarr-config` e `qbittorrent-config` para `backup/*.tgz` (pasta no `.gitignore`; contém segredos).
- `import-volumes.sh`: importa esses `.tgz` na VPS para volumes vazios (recusa sobrescrever). Testado com volumes descartáveis (exportar → importar → recusa na segunda vez).

**Procedimento para produção (decisão do admin: copiar os volumes):**
1. No PC: `docker compose stop prowlarr qbittorrent` (cópia consistente), depois `.\tools\export-volumes.ps1`.
2. Copiar `backup/` e `tools/import-volumes.sh` para a VPS (`scp`).
3. Subir a stack no Coolify uma vez para criar os volumes, **parar** `prowlarr` e `qbittorrent`, descobrir os nomes (`docker volume ls`, com prefixo do Coolify) e apagar/esvaziar os dois volumes de configuração criados.
4. `sh tools/import-volumes.sh ./backup <volume-prowlarr> <volume-qbittorrent>`, iniciar os dois serviços e **apagar o `backup/`** da VPS e do PC.
5. Conferir: `PROWLARR_API_KEY` na VPS = a do plugin `prowlarr.json` importado (ou editar o arquivo no volume); `QBIT_USER`/`QBIT_PASS` iguais aos da WebUI importada.
- Limites: a cópia **não inclui o banco** (`postgres-data`: perfis, lista, progresso) nem leva ajuste de rede (DNS/Cloudflare podem falhar de forma diferente na VPS; rodar o `prowlarr-setup.ps1` por túnel SSH retesta os indexadores). Os volumes carregam a chave do Prowlarr e o hash da senha da WebUI: tratar o `.tgz` como segredo.

### 12.7 Validação na Smart TV (29/11/2026)
O admin abriu `http://<IP do PC>:5173` (Vite em modo `dev:stack`, stack real) numa Smart TV, **fez login com o teclado na tela e reproduziu um episódio de Mr. Robot, "tudo ok"** (relato do admin; modelo e navegador da TV **não informados**, a registrar aqui). Para isso foi preciso remover duas regras de bloqueio do `node.exe` no firewall do Windows e criar uma regra de entrada só para a porta 5173 na rede local.

**O que isso confirma (num episódio, uma TV):** D-pad e teclado na tela no login, sessão, catálogo, busca de fonte pelo Prowlarr direto e reprodução do arquivo servido pelo streamer com URL assinada.
**Efeito sobre as pendências:** o remux/HLS deixa de ser urgente para esta TV, mas **não está descartado**: foi um episódio, não se sabe o contêiner/áudio dele (se MKV, AC3, DTS) e outras releases podem não tocar. Continuam sem teste na TV: cookie/`localStorage` entre reinícios, Voltar e Play/Pause do controle, legendas, Anterior/Próximo, filme, desempenho em uso longo, tela cheia e celular.

### 12.8 Preparação do deploy (29/11/2026)
- Repositório git criado e enviado ao GitHub (`Psiconaut4/pirateflix`, **público por decisão do admin**; varredura de segredos feita: nenhum valor do `.env`, e-mail corporativo, nome da empresa ou IP da rede nos arquivos versionados).
- Imagens fixadas: qBittorrent `5.3.1` e Prowlarr `version-3.1.0.5799` (as versões em uso nos testes). `postgres:17-alpine`, `nginx:alpine`, `node:22-alpine` e `golang:1.27-alpine` seguem por versão maior/rolante.
- Guia `DEPLOY.md` na raiz: pré-requisitos, recurso Docker Compose no Coolify (domínio só no `web`), tabela de variáveis, importação dos volumes, conferências e limites. Não verificado: tudo que depende da VPS e do Coolify (interface, HTTPS, porta P2P pública, `TRUSTED_PROXY_HOPS`, RAM, DNS dos indexadores).

### 12.9 Deploy no Coolify e verificação em produção (29/11/2026)
- **Feito:** projeto "Pirateflix" no Coolify (v4.7.10), recurso Docker Compose a partir do repositório público, domínio `https://stream.diskprato.tech` atribuído só ao serviço `web` (porta 80), variáveis cadastradas (segredos novos para `POSTGRES_PASSWORD` e `STREAM_SECRET`; `ADMIN_PASSWORD` definida pelo admin e **a trocar no primeiro acesso**; `TMDB_API_KEY`, `PROWLARR_API_KEY`, `QBIT_USER`/`QBIT_PASS` reaproveitados do `.env` local para os volumes importados casarem). HTTPS funcionando.
- **Firewall do servidor:** o `ufw` (política de encaminhamento `deny`) bloqueava a porta P2P. Foram criadas duas regras de rota (TCP e UDP, porta 42069) para a sub-rede da stack. TCP verificado de fora; **UDP não testado**.
- **Volumes:** configuração do qBittorrent (plugins) e do Prowlarr (indexadores) levada em pacotes enxutos pelo terminal do Coolify, com checagem de checksum.
- **Bug de produção achado e corrigido:** o `config.xml` importado do Prowlarr tinha `AllowedHosts=192.168.0.1`, então o Prowlarr devolvia 400 para a api e a busca falhava ("fora do ar"). Trocado para `*` no volume (documentado em `DEPLOY.md`). Depois: Mr. Robot S01E01 volta com 14 fontes.
- **Verificado em produção (Chrome):** login, catálogo real (196 filmes nas fileiras), busca de um filme sorteado e reprodução (~35 s do clique até o vídeo andar, 1 amostra).
- **Pendências:** trocar a senha do admin; UDP 42069 de fora; consumo de RAM do streamer e vários streams; limite de login atrás do proxy (`TRUSTED_PROXY_HOPS`); o qBittorrent no servidor devolve só links `.torrent` (sem magnet) do LimeTorrents, que a api descarta (o Prowlarr cobre); fazer backup do banco (`pg_dump`).

### 12.10 Teste de RAM do streamer com vários streams, em produção (29/11/2026)
**Cenário:** VPS de 8 GB de RAM e 2 vCPUs (compartilhada com outros projetos), streamer com limite de container de 768 MiB e `GOMEMLIMIT=512MiB`. Conteúdo de licença livre (4 versões do Sintel, de 143 a 584 MB, = 4 torrents distintos). Cada stream lido a ~1,5 MB/s com saltos de posição (seeks) a cada 40 a 60 s, pela api e pelo nginx reais (URL assinada). Fases acumulativas: 1 stream (2 min), 3 (2,5 min) e 4 (3 min). Um quinto (Big Buck Bunny, 1 fonte de baixa disponibilidade) **falhou** em iniciar, então o máximo testado foi **4 simultâneos**. Amostra a cada ~3 s com `docker stats` e `/api/status` do streamer.

| Fase | RAM do container (média / pico) | Heap Go (pico) | Runtime Go (pico) | CPU (pico) |
|---|---|---|---|---|
| Antes (base) | 68 / 78 MiB | 19 MB | 38 MB | 28% |
| 1 stream | 85 / 101 MiB | 29 MB | 46 MB | 96% (partida) |
| 3 streams | 302 / 494 MiB | 28 MB | 50 MB | 36% |
| 4 streams | 447 / 457 MiB | 13 MB | 50 MB | 32% |
| 1 min após encerrar | 431 MiB | 5 MB | 50 MB | 2% |

**Leitura:**
- A **memória de processo (anon) ficou em ~15 MB** no cgroup e o heap do Go em ≤ 29 MB: a meta de RAM do streamer (< 150 MB, seção 6) foi atendida com folga neste cenário.
- O número alto de `docker stats` (até **494 MiB de 768 MiB**) é **cache de página** dos arquivos gravados (`file` = 730 MB no cgroup contra `anon` = 15 MB). O kernel libera esse cache sob pressão; não houve OOM nem reinício (`OOMKilled=false`, 0 reinícios). Mas o uso fica **colado no limite do container** (~93%), o que mascara a medida real e pode causar lentidão de escrita.
- Depois de encerrar os streams a memória **não cai na hora**: o torrent permanece até o `janitor` (ociosidade de 600 s) e o cache segue; o diretório de cache tinha **689 MB** para 4 a 5 torrents. **Não há cota de disco por sessão** (pendência da seção 8): com arquivos grandes e muitos streams o disco (68 GB livres) pode encher até a limpeza.
- A **CPU chega a 96% na partida do primeiro stream** (verificação do arquivo e ffprobe) numa VPS de 2 vCPUs: várias partidas simultâneas podem saturar.
- Estranho **não investigado**: o `/api/status` do streamer mostrou entre 2 e 5 torrents ativos durante as fases, sem bater com o número de streams (4). Pode ser sobra de tentativas com fallback e de sessões anteriores; confirmar.

**Limites deste teste:** 1 execução, 4 streams, arquivos pequenos (143 a 584 MB; filmes reais costumam ter 2 a 10 GB), ritmo de 1,5 MB/s, ~10 min, nenhuma medição de banda da VPS nem de latência de seek. **Próximos passos sugeridos:** cota de disco por sessão e `IDLE_TTL_SEC` menor; ajustar o limite do container olhando a memória anônima (não o cache); repetir com arquivos grandes e mais streams; medir a banda de saída da VPS.

### 12.11 Áudio sem som (AC3/DTS) e modo compat (29/11/2026)
**Relato:** títulos (ex.: The Big Bang Theory) tocam sem áudio, principalmente no celular; e o aviso "Não achamos versão dublada…" não saía da tela. **Causa provável (não confirmada com o `ffprobe` do arquivo real):** releases com áudio AC3/E-AC3/DTS, que o `<video>` não decodifica; o streamer só entregava o arquivo por Range.

**Feito:**
- Aviso de idioma some após 8 s (`PlayerView.vue`).
- **Modo compat:** a api (`play/compat.go`, `pickAudio`) escolhe a faixa de áudio do idioma preferido e liga o modo quando o codec não é aac/mp3/opus/vorbis/flac **ou** a faixa não é a primeira do arquivo (o navegador não troca de faixa). A URL ganha `&compat=1&audio=K` (fora da assinatura) e a resposta, `compat: true`. O streamer (`compat.go`) roda `ffmpeg -c:v copy -c:a aac -ac 2` e devolve MP4 fragmentado, sem Range; até `COMPAT_MAX` (padrão 3) conversões simultâneas, 503 acima disso. O player busca por tempo com `&start=` (ffmpeg cai no keyframe anterior) e desloca os cues das legendas por `baseOffset`.
- Testes de unidade (api e streamer) e conversão conferida com ffmpeg local (AC3 5.1 → H.264 copiado + AAC estéreo).

**Não verificado:** reprodução real no Chrome Android/celular, busca (seek) e legenda em compat, uso de CPU/RAM na VPS. **Limites conhecidos:** iOS/Safari exige Range e provavelmente não toca o fluxo compat; HEVC não é tratado; a imagem pode começar alguns segundos antes do ponto buscado.

### 12.12 Legendas online (OpenSubtitles) e teste dos indexadores (29/11/2026)
**Legenda lenta:** a embutida em MKV exige baixar o arquivo todo (10.8). Agora, na preparação da reprodução, a api **pesquisa** no OpenSubtitles por ID do TMDB (filme: `tmdb_id`; episódio: `parent_tmdb_id` + temporada + episódio; idiomas pt-br, pt-pt, en), sem gastar cota. Escolhe uma legenda por idioma (sem marcação para surdos, pt-BR sobre pt-PT, mais baixada) e a oferece como faixa **"… (online)"**, pronta na hora. Ordem das faixas: arquivos do torrent, online, embutidas; a automática segue a regra de 10.8 (com a online antes da embutida). Não pesquisa quando o torrent já traz legenda de arquivo no idioma preferido.
- **Download** (gasta cota) só quando o player pede a legenda: `GET /api/xsubs/{play_id}?track=&exp=&sig=[&offset_ms=]`, URL assinada pela api (o `<track>` não envia cabeçalho). Uma vez por `file_id` (cache em memória, 300 entradas; perde-se ao reiniciar a api); a conversão SRT→WebVTT e o ajuste de sincronia são refeitos a cada pedido sem novo download. Trata BOM e ISO-8859-1/CP1252.
- **Configuração:** `OPENSUBTITLES_API_KEY`, `OPENSUBTITLES_USER` e `OPENSUBTITLES_PASS` (Coolify). Sem os três, o recurso fica desligado. Nunca em log nem em erro. 429 vira *backoff* (respeita `Retry-After`); 406 = cota esgotada (a faixa some do uso, a reprodução segue).
- **Não verificado:** nenhuma chamada real (sem chave aqui). Os nomes de campos e parâmetros da API v1 foram escritos conforme a documentação pública lembrada e testados só contra um servidor simulado; **conferir com a conta real**. Cota diária de downloads e se o uso exige plano comercial: continuam a confirmar (10.2). Web não mudou.

**Indexadores (teste real, Prowlarr 3.1.0.5799 local, rede do admin):**
| Indexador | Resultado | Causa |
|---|---|---|
| YTS, The Pirate Bay, Nyaa.si | passam | — |
| Internet Archive | passou desta vez (falhara antes) | instável |
| LimeTorrents | **passa com DNS público** | o DNS padrão não resolvia; mas **não traz infohash** (só `.torrent`), então a api o descarta |
| EZTV | com DNS público, **bloqueado pelo Cloudflare** | `eztvx.to` não resolvia no DNS padrão; resolvido, cai no Cloudflare |
| 1337x, KickassTorrents | bloqueados pelo Cloudflare | exigem FlareSolverr |
| TorrentGalaxy, TorLock, MagnetDL, Torrents.csv, TokyoTosho | indisponíveis no catálogo público | — |
- **Correção feita:** `docker-compose.yml` (serviço `prowlarr`) ganhou `dns: 1.1.1.1, 8.8.8.8` e IPv6 desligado (o container não tem rota IPv6 e tentava o AAAA primeiro).
- **Resta:** EZTV (o principal para séries), 1337x e KAT só voltam com **FlareSolverr** (mais um container + configurar proxy no Prowlarr). A VPS pode se comportar diferente da rede local; reteste lá com `tools/prowlarr-setup.ps1` por túnel SSH.

### 12.13 "Só carregando": teste no navegador e tentativa de fontes em paralelo (29/11/2026)
**Teste real (Chrome, stream.diskprato.tech, The Big Bang Theory T1E1):** não tocou. Busca de versões ~40 s, depois "Preparando…" ~60 s e "Tentando outra versão…"; o player desistiu aos ~160 s. **Logs:** duas fontes (`6693ca89…`, `8546f60b…`) falham com "timeout aguardando metadados do torrent" (sem peers, apesar de seeds > 0 no indexador); cada uma custava 60 s e a api tentava até 3 em sequência, passando do limite do player. O pack `The Big Bang Theory S01-S10` conecta em ~3 s e passa na verificação (provável próxima tentativa; não confirmado). O áudio/compat e a legenda online **não chegaram a ser testados** (nada reproduziu). Uma linha `Hexed.2026.camrip` nos logs era quase certamente um teste do admin, de outro título: **não há evidência de fonte errada escolhida pelo ranking**.

**Mudanças:**
- `INFO_WAIT_SEC` do streamer: padrão 60 → **25 s** (passado pelo compose); `addTimeout` da api 80 → 40 s.
- **Corrida de fontes** (`play/race.go`): rodadas de **2 fontes ao mesmo tempo**, até **4** por reprodução; a primeira que ficar pronta vence, as outras são canceladas e removidas do streamer. Escolha explícita do usuário e fonte salva vão **sozinhas** na 1ª rodada (para não trocar a versão pedida). Pior caso cai de ~3 min para ~1 min.
- Ranking: releases de cinema (cam, camrip, hdcam, hdts, telesync, telecine, hdtc, dvdscr, screener, pre-dvd) vão para trás, depois do risco e antes do idioma.
- Player: limite do cliente 150 → 240 s.
- Testes: corrida (vencedora e perdedora removida, ambas falham/suspeita, duas prontas mantêm só uma, pânico isolado) e ranking de cam. O detector de corrida do Go (`-race`) não roda aqui (sem cgo).

**Não verificado:** nada disso em produção (falta redeploy); 25 s pode ser curto para torrents lentos mas vivos (ajustável por `INFO_WAIT_SEC` no Coolify); a latência de ~40 s da **busca** de versões não foi tocada; dois torrents em paralelo usam mais RAM/banda do streamer por alguns segundos.
