# Deploy do Pirateflix (VPS Linux + Coolify)

Guia de produção. Nenhum valor real de segredo vai neste arquivo: gere cada um na VPS e cadastre **só**
nas variáveis de ambiente do Coolify. O que não foi verificado está marcado com **[não verificado]**.

## 1. Pré-requisitos
- VPS Linux com Docker e Coolify instalados, e um **domínio** apontando para a VPS (registro A/AAAA).
- Firewall da VPS liberando **443/80** (proxy do Coolify) e **42069 TCP e UDP** (porta BitTorrent do
  streamer, a única porta de aplicação aberta direto para a internet).
- Acesso SSH (para túnel até o Prowlarr e o qBittorrent, que **não** ficam na internet).
- Chave da API do TMDB (da sua conta) e, opcionalmente, os volumes de configuração exportados com
  `tools/export-volumes.ps1` (ver `plan.md`, seção 12.6).

## 2. Criar o recurso no Coolify
1. Novo recurso → **Docker Compose** a partir do repositório (`docker-compose.yml` na raiz, branch `main`).
2. Atribuir o domínio **somente ao serviço `web`** (porta 80 do container). Nenhum domínio para
   `streamer`, `qbittorrent`, `prowlarr`, `api` nem `postgres`. O HTTPS (Let's Encrypt) fica a cargo do
   proxy do Coolify. **[não verificado: o passo exato na interface da versão do Coolify instalada]**
3. Cadastrar as variáveis da seção 3 antes do primeiro deploy.
4. O perfil `dev` e o `tools` do compose **não** devem ser habilitados em produção (`devserver` e
   `sources` são ferramentas de teste).

## 3. Variáveis de ambiente (cadastrar no Coolify; gerar valores NOVOS na VPS)
| Variável | Obrigatória | Como obter / observação |
|---|---|---|
| `POSTGRES_PASSWORD` | sim | `openssl rand -hex 16` (evite espaços, aspas e `\`) |
| `STREAM_SECRET` | sim | `openssl rand -hex 32`; assina as URLs de vídeo e legenda |
| `ADMIN_PASSWORD` | sim | senha inicial do admin (só vale na 1ª inicialização, quando não há perfis); troque depois em Configurações |
| `ADMIN_USER` | não | padrão `admin` |
| `TMDB_API_KEY` | sim | chave da sua conta TMDB |
| `OPENSUBTITLES_API_KEY`, `OPENSUBTITLES_USER`, `OPENSUBTITLES_PASS` | não | legendas online (OpenSubtitles); sem os três, ficam desligadas |
| `PROWLARR_API_KEY` | sim p/ Prowlarr | `openssl rand -hex 16`; precisa ser igual à do `prowlarr.json` do plugin (seção 5) |
| `QBIT_USER`, `QBIT_PASS` | sim | credenciais da WebUI do qBittorrent (as mesmas do volume importado, se importar) |
| `QBIT_PLUGINS` | não | vazio = só plugins ativados |
| `TZ` | não | padrão `America/Sao_Paulo` |
| `TRUSTED_PROXY_HOPS` | não | padrão 2 (proxy do Coolify + nginx do `web`); define de onde a api lê o IP do cliente no limite de tentativas de login **[não verificado em produção]** |
| `STREAM_URL_TTL_MIN`, `IDLE_TTL_SEC`, `READAHEAD_MB`, `STREAMER_MEM_LIMIT`, `STREAMER_GOMEMLIMIT` | não | pontos de partida; medir na VPS |

## 4. Primeiro deploy
1. Fazer o deploy; conferir que `postgres`, `api`, `streamer`, `web`, `qbittorrent` e `prowlarr` ficam saudáveis.
2. Abrir `https://<seu-dominio>`, entrar com `ADMIN_USER` e `ADMIN_PASSWORD` e **trocar a senha** em Configurações.
3. Criar os perfis dos usuários em Configurações → Administração.

## 5. Busca de fontes (qBittorrent e Prowlarr)
Os dois guardam configuração nos volumes (`qbittorrent-config`, `prowlarr-config`), que na VPS nascem vazios.
- **Opção escolhida:** importar os volumes do PC com `tools/export-volumes.ps1` (PC) e
  `tools/import-volumes.sh` (VPS), com `qbittorrent` e `prowlarr` parados e os volumes vazios. Depois
  confira `PROWLARR_API_KEY` (igual à chave dentro de `prowlarr.json` do volume importado, ou edite o arquivo)
  e `QBIT_USER`/`QBIT_PASS`. Apague os `.tgz` depois (contêm segredos).
- **Alternativa:** refazer pela interface (túnel SSH): `ssh -L 19696:127.0.0.1:19696 -L 18081:127.0.0.1:18081 usuario@vps`,
  depois `http://127.0.0.1:19696` (Prowlarr) e `http://127.0.0.1:18081` (qBittorrent). Para o Prowlarr,
  `tools/prowlarr-setup.ps1 -Url http://127.0.0.1:19696` recadastra e testa os indexadores.
- O resultado dos indexadores depende da rede/DNS da VPS e pode diferir do PC.
- **Atenção (aconteceu no primeiro deploy):** o `config.xml` do Prowlarr importado do PC pode trazer
  `<AllowedHosts>` com um valor local (ex.: `192.168.0.1`). Nesse caso o Prowlarr responde **HTTP 400**
  para a api (`prowlarr:9696`) e a busca mostra "A busca de versões está fora do ar". Corrija com o
  container parado: `sed -i 's|<AllowedHosts>[^<]*</AllowedHosts>|<AllowedHosts>*</AllowedHosts>|' config.xml`
  no volume `prowlarr-config` e inicie de novo. Teste: `wget -qO- http://prowlarr:9696/ping` de dentro do
  container da api deve devolver `{"status":"OK"}`.

## 6. Conferências depois de subir
- Reproduzir um filme e um episódio de série; checar o tempo até começar e o consumo de RAM do `streamer`
  (limite de partida: 768 MB).
- Acessar `/api/status` (logado) pela tela Configurações → Sobre: busca, reprodução e banco "funcionando".
- Testar o limite de tentativas de login (várias senhas erradas) e a revogação de aparelhos.
- Confirmar que as portas 18080, 18081, 19696 e 5432 **não** respondem pela internet.
- Verificar a porta 42069 de fora (TCP e UDP).

## 7. Limites conhecidos
- O banco (`postgres-data`) não é levado pelos scripts de volume; faça backup próprio (`pg_dump`).
- Sem remux/HLS: arquivos que a TV não toca (contêiner/áudio) ainda podem falhar.
- Imagens com versão fixa: qBittorrent `5.3.1`, Prowlarr `version-3.1.0.5799`. Atualize de forma deliberada.
