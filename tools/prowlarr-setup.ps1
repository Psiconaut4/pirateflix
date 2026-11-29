<#
  Cadastra no Prowlarr os indexadores PUBLICOS desejados e testa cada um (so os que passam ficam).
  Idempotente: o que ja existe e' ignorado. Nao imprime a chave de API.

  Uso (Windows, PowerShell):
    .\tools\prowlarr-setup.ps1                       # Prowlarr local (porta de PROWLARR_PORT no .env)
    .\tools\prowlarr-setup.ps1 -Url http://127.0.0.1:19696 -Indexers 'YTS','The Pirate Bay'

  Na VPS: abra um tunel SSH para a porta do Prowlarr e use -Url com a porta do tunel; a chave vem do
  .env desta pasta (PROWLARR_API_KEY) ou de -ApiKey.

  Resultado conhecido (29/11/2026, rede do admin): YTS, The Pirate Bay e Nyaa.si passam; EZTV e
  LimeTorrents falham por DNS; 1337x e' bloqueado pelo Cloudflare (exigiria FlareSolverr).
#>
param(
  [string]$Url,
  [string]$ApiKey,
  [string[]]$Indexers = @('YTS', 'EZTV', '1337x', 'The Pirate Bay', 'TorrentGalaxy', 'Nyaa.si', 'LimeTorrents', 'TorLock', 'MagnetDL', 'Internet Archive', 'TokyoTosho', 'kickasstorrents.to', 'Torrents.csv')
)
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
$e = @{}
$envFile = Join-Path $root '.env'
if (Test-Path $envFile) {
  Get-Content $envFile | Where-Object { $_ -match '^[A-Z_]+=' } | ForEach-Object { $kv = $_ -split '=', 2; $e[$kv[0]] = $kv[1] }
}
if (-not $ApiKey) { $ApiKey = $e['PROWLARR_API_KEY'] }
if (-not $ApiKey) { throw 'Defina PROWLARR_API_KEY no .env ou passe -ApiKey.' }
if (-not $Url) { $port = $e['PROWLARR_PORT']; if (-not $port) { $port = 19696 }; $Url = "http://127.0.0.1:$port" }
$b = "$($Url.TrimEnd('/'))/api/v1"
$h = @{ 'X-Api-Key' = $ApiKey }

# No PowerShell 5.1 as listas JSON chegam como um objeto so; ForEach-Object { $_ } desfaz isso.
function Get-List($u) { Invoke-RestMethod $u -Headers $h | ForEach-Object { $_ } }

$profileId = (Get-List "$b/appprofile" | Select-Object -First 1).id
$schemas = Get-List "$b/indexer/schema"
$existing = @(Get-List "$b/indexer" | ForEach-Object { $_.name })

foreach ($name in $Indexers) {
  $s = $schemas | Where-Object { $_.name -eq $name -and $_.privacy -eq 'public' } | Select-Object -First 1
  if (-not $s) { '{0,-20} indisponivel no catalogo (publico)' -f $name; continue }
  if ($existing -contains $name) { '{0,-20} ja cadastrado' -f $name; continue }
  $s.enable = $true
  $s.appProfileId = $profileId
  $body = [Text.Encoding]::UTF8.GetBytes(($s | ConvertTo-Json -Depth 20))
  try {
    $req = [Net.WebRequest]::Create("$b/indexer"); $req.Method = 'POST'; $req.ContentType = 'application/json'
    $req.Headers.Add('X-Api-Key', $ApiKey)
    $st = $req.GetRequestStream(); $st.Write($body, 0, $body.Length); $st.Close()
    $null = $req.GetResponse()
    '{0,-20} cadastrado e testado' -f $name
  } catch [Net.WebException] {
    $txt = ''
    try { $txt = (New-Object IO.StreamReader($_.Exception.Response.GetResponseStream())).ReadToEnd() } catch {}
    $msg = ([regex]::Match($txt, '"errorMessage":\s*"([^"]{0,140})')).Groups[1].Value
    '{0,-20} FALHOU no teste: {1}' -f $name, $msg
  }
}
'--- cadastrados agora:'
Get-List "$b/indexer" | ForEach-Object { '{0,-20} ativo={1}' -f $_.name, $_.enable }
'--- teste de busca ("American Pie"):'
$r = @(Get-List "$b/search?query=$([uri]::EscapeDataString('American Pie'))&type=search&limit=100")
('{0} resultados; por indexador: ' -f $r.Count) + (($r | Group-Object indexer | ForEach-Object { "$($_.Name)=$($_.Count)" }) -join ' ')
'  com infohash: ' + @($r | Where-Object { $_.infoHash }).Count