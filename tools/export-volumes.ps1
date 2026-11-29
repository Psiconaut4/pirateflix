<#
  Exporta os volumes de CONFIGURACAO do Pirateflix para arquivos .tgz em .\backup\ (pasta ignorada
  pelo git). Eles contem SEGREDOS (chave do Prowlarr, hash da senha da WebUI do qBittorrent): nao
  versione, nao envie por canais abertos; apague depois de importar.

  Uso:  .\tools\export-volumes.ps1                  # projeto "p4stream" (padrao)
        .\tools\export-volumes.ps1 -Project p4stream -Volumes prowlarr-config,qbittorrent-config

  Volumes por padrao: prowlarr-config (indexadores) e qbittorrent-config (plugins de busca e
  configuracao da WebUI). NAO inclui postgres-data (usuarios, listas, progresso), streamer-cache
  (temporario) nem qbittorrent-downloads. Para levar o banco, veja o plano (12.6).
  Dica: pare os containers antes (docker compose stop prowlarr qbittorrent) para copia consistente.
#>
param(
  [string]$Project = 'p4stream',
  [string[]]$Volumes = @('prowlarr-config', 'qbittorrent-config')
)
# docker escreve mensagens normais em stderr (ex.: baixar imagem): no PS 5.1 isso viraria erro; confiamos em $LASTEXITCODE.
$ErrorActionPreference = 'Continue'
$root = Split-Path -Parent $PSScriptRoot
$out = Join-Path $root 'backup'
New-Item -ItemType Directory -Force $out | Out-Null
foreach ($v in $Volumes) {
  $vol = "${Project}_$v"
  docker volume inspect $vol *> $null
  if ($LASTEXITCODE -ne 0) { Write-Warning "volume $vol nao existe; pulando"; continue }
  # tar dentro de um container: preserva dono e permissoes como estao no volume
  docker run --rm -v "${vol}:/v:ro" -v "${out}:/out" alpine tar czf "/out/$v.tgz" -C /v .
  if ($LASTEXITCODE -ne 0) { throw "falha ao exportar $vol" }
  '{0} -> backup\{1}.tgz' -f $vol, $v
}
'Pronto. Copie a pasta backup\ para a VPS (scp) e rode tools/import-volumes.sh la.'