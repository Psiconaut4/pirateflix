#!/bin/sh
# Importa os volumes de configuracao exportados por tools/export-volumes.ps1 (arquivos .tgz) para a VPS.
#
# Uso:  sh tools/import-volumes.sh <pasta-com-os-tgz> <volume-prowlarr> <volume-qbittorrent>
# Ex.:  sh tools/import-volumes.sh ./backup abc123_prowlarr-config abc123_qbittorrent-config
#
# No Coolify os volumes do compose recebem um prefixo (veja com `docker volume ls`). Rode com os
# containers prowlarr e qbittorrent PARADOS, e inicie-os depois. NAO sobrescreve volume que ja tem
# conteudo: apague o volume antes se for mesmo a intencao.
set -eu

dir=${1:?pasta com prowlarr-config.tgz e qbittorrent-config.tgz}
vol_prowlarr=${2:?nome do volume do prowlarr}
vol_qbit=${3:?nome do volume do qbittorrent}

import_one() {
  tgz="$1"; vol="$2"
  [ -f "$tgz" ] || { echo "arquivo nao encontrado: $tgz" >&2; exit 1; }
  docker volume create "$vol" >/dev/null
  if [ -n "$(docker run --rm -v "$vol:/v:ro" alpine ls -A /v)" ]; then
    echo "volume $vol ja tem conteudo; nao vou sobrescrever (apague-o antes se quiser)" >&2
    exit 1
  fi
  docker run --rm -v "$vol:/v" -v "$(cd "$(dirname "$tgz")" && pwd):/in:ro" alpine \
    tar xzf "/in/$(basename "$tgz")" -C /v
  echo "$tgz -> $vol"
}

import_one "$dir/prowlarr-config.tgz" "$vol_prowlarr"
import_one "$dir/qbittorrent-config.tgz" "$vol_qbit"

cat <<'MSG'

Importado. Confira ANTES de subir:
 1) PROWLARR_API_KEY na VPS: o plugin "prowlarr" do qBittorrent (prowlarr.json no volume) guarda a
    chave usada no PC. Use a MESMA chave nas variaveis do Coolify, ou edite essa chave em
    /config/qBittorrent/nova3/engines/prowlarr.json.
 2) QBIT_USER e QBIT_PASS na VPS devem ser os mesmos da WebUI importada (senao a api nao loga).
 3) Os containers rodam com PUID/PGID 1000; o tar preservou o dono dos arquivos.
 4) config.xml do Prowlarr: se tiver <AllowedHosts> com valor do PC (ex.: 192.168.0.1), o Prowlarr
    responde 400 para a api. Troque por * (veja DEPLOY.md, secao 5) com o container parado.
MSG