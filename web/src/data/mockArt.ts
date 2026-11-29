// Imagens fictícias geradas em SVG (data URL). Sem imagens externas nem de terceiros.

function seeded(seed: number): () => number {
  let s = (Math.abs(Math.floor(seed)) * 9301 + 49297) % 233280
  return () => {
    s = (s * 9301 + 49297) % 233280
    return s / 233280
  }
}

function esc(t: string): string {
  return t.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
}

function toUri(svg: string): string {
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(svg)
}

function wrap(title: string, maxChars: number, maxLines: number): string[] {
  const words = title.split(' ')
  const lines: string[] = []
  let cur = ''
  for (let i = 0; i < words.length; i++) {
    const w = words[i]
    if (cur && (cur + ' ' + w).length > maxChars) {
      lines.push(cur)
      cur = w
    } else {
      cur = cur ? cur + ' ' + w : w
    }
  }
  if (cur) lines.push(cur)
  return lines.slice(0, maxLines)
}

const cache: { [key: string]: string } = {}

/** Pôster 2:3. */
export function posterArt(id: number, title: string): string {
  const key = 'p' + id
  if (cache[key]) return cache[key]
  const rnd = seeded(id)
  const h = Math.floor(rnd() * 360)
  const h2 = (h + 40 + Math.floor(rnd() * 60)) % 360
  let shapes = ''
  for (let i = 0; i < 6; i++) {
    const cx = Math.floor(rnd() * 300)
    const cy = Math.floor(rnd() * 330)
    const r = 30 + Math.floor(rnd() * 90)
    shapes +=
      '<circle cx="' + cx + '" cy="' + cy + '" r="' + r + '" fill="hsl(' +
      ((h + i * 25) % 360) + ',70%,' + (35 + Math.floor(rnd() * 25)) + '%)" fill-opacity="0.35"/>'
  }
  const lines = wrap(title, 13, 3)
  let text = ''
  for (let i = 0; i < lines.length; i++) {
    text +=
      '<text x="150" y="' + (365 + i * 34) +
      '" text-anchor="middle" font-family="Arial,Helvetica,sans-serif" font-weight="700" font-size="28" fill="#ffffff">' +
      esc(lines[i]) + '</text>'
  }
  const svg =
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 300 450" width="300" height="450">' +
    '<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">' +
    '<stop offset="0" stop-color="hsl(' + h + ',65%,30%)"/>' +
    '<stop offset="1" stop-color="hsl(' + h2 + ',70%,14%)"/></linearGradient></defs>' +
    '<rect width="300" height="450" fill="url(#g)"/>' + shapes +
    '<rect y="300" width="300" height="150" fill="#000000" fill-opacity="0.45"/>' + text + '</svg>'
  cache[key] = toUri(svg)
  return cache[key]
}

/** Backdrop 16:9, sem texto. */
export function backdropArt(id: number): string {
  const key = 'b' + id
  if (cache[key]) return cache[key]
  const rnd = seeded(id + 7)
  const h = Math.floor(rnd() * 360)
  const h2 = (h + 50 + Math.floor(rnd() * 80)) % 360
  let shapes = ''
  for (let i = 0; i < 7; i++) {
    const cx = Math.floor(rnd() * 1280)
    const cy = Math.floor(rnd() * 720)
    const r = 80 + Math.floor(rnd() * 260)
    shapes +=
      '<circle cx="' + cx + '" cy="' + cy + '" r="' + r + '" fill="hsl(' +
      ((h + i * 20) % 360) + ',70%,' + (30 + Math.floor(rnd() * 25)) + '%)" fill-opacity="0.3"/>'
  }
  const svg =
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1280 720" width="1280" height="720">' +
    '<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">' +
    '<stop offset="0" stop-color="hsl(' + h + ',60%,26%)"/>' +
    '<stop offset="1" stop-color="hsl(' + h2 + ',65%,12%)"/></linearGradient></defs>' +
    '<rect width="1280" height="720" fill="url(#g)"/>' + shapes + '</svg>'
  cache[key] = toUri(svg)
  return cache[key]
}

/** Miniatura de episódio 16:9 com o número. */
export function stillArt(seed: number, label: string): string {
  const key = 's' + seed + label
  if (cache[key]) return cache[key]
  const rnd = seeded(seed + 31)
  const h = Math.floor(rnd() * 360)
  const svg =
    '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 180" width="320" height="180">' +
    '<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1">' +
    '<stop offset="0" stop-color="hsl(' + h + ',55%,28%)"/>' +
    '<stop offset="1" stop-color="hsl(' + ((h + 60) % 360) + ',60%,15%)"/></linearGradient></defs>' +
    '<rect width="320" height="180" fill="url(#g)"/>' +
    '<circle cx="' + Math.floor(60 + rnd() * 200) + '" cy="' + Math.floor(40 + rnd() * 100) +
    '" r="' + Math.floor(30 + rnd() * 50) + '" fill="#ffffff" fill-opacity="0.12"/>' +
    '<text x="160" y="108" text-anchor="middle" font-family="Arial,Helvetica,sans-serif" font-weight="700" font-size="64" fill="#ffffff" fill-opacity="0.85">' +
    esc(label) + '</text></svg>'
  cache[key] = toUri(svg)
  return cache[key]
}
