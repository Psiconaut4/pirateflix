// Catálogo fictício do modo demonstração: 30 títulos inventados (18 filmes e 12 séries).
import type { CastMember, Episode, Home, HomeRow, Item, ItemDetail, MediaType, SeasonDetail } from '../types'
import { backdropArt, posterArt, stillArt } from './mockArt'

interface Seed {
  id: number
  type: MediaType
  title: string
  year: number
  genres: string[]
  runtime: number
  hook: string
}

function m(id: number, title: string, year: number, genres: string[], runtime: number, hook: string): Seed {
  return { id, type: 'movie', title, year, genres, runtime, hook }
}

function s(id: number, title: string, year: number, genres: string[], runtime: number, hook: string): Seed {
  return { id, type: 'tv', title, year, genres, runtime, hook }
}

const SEEDS: Seed[] = [
  m(1001, 'A Maré Perdida', 2024, ['Aventura', 'Drama'], 118, 'Uma família de pescadores encontra um mapa que muda o destino da vila.'),
  m(1002, 'Código Vermelho', 2023, ['Ação', 'Suspense'], 104, 'Uma analista tem poucas horas para impedir um apagão em toda a cidade.'),
  m(1003, 'O Último Farol', 2022, ['Drama', 'Mistério'], 126, 'O novo guardião descobre que o farol guarda segredos de décadas.'),
  m(1004, 'Noite em Marte', 2025, ['Ficção científica', 'Aventura'], 132, 'A primeira colônia marciana enfrenta uma tempestade sem previsão de fim.'),
  m(1005, 'Casa dos Ventos', 2021, ['Drama', 'Romance'], 109, 'Duas irmãs herdam uma casa antiga e um amor que ninguém esperava.'),
  m(1006, 'Operação Estrela', 2024, ['Ação', 'Comédia'], 98, 'Agentes desastrados precisam proteger um astro de cinema muito vaidoso.'),
  m(1007, 'O Jardim de Vidro', 2020, ['Fantasia', 'Drama'], 121, 'Num jardim onde tudo é frágil, uma menina aprende a cuidar do impossível.'),
  m(1008, 'Cidade Submersa', 2023, ['Ficção científica', 'Suspense'], 115, 'Mergulhadores exploram uma metrópole engolida pelo oceano.'),
  m(1009, 'Rota Sem Volta', 2022, ['Ação', 'Aventura'], 107, 'Uma travessia de caminhão pelo deserto vira uma corrida contra o tempo.'),
  m(1010, 'Cartas ao Amanhã', 2025, ['Romance', 'Drama'], 112, 'Cartas escritas no passado começam a chegar à pessoa certa.'),
  m(1011, 'Os Guardiões do Vale', 2021, ['Fantasia', 'Aventura'], 129, 'Um grupo improvável protege um vale encantado de uma antiga ameaça.'),
  m(1012, 'Dois Passos do Abismo', 2024, ['Suspense', 'Mistério'], 101, 'Um desaparecimento na montanha reúne pessoas que não se conhecem.'),
  m(1013, 'A Grande Escapada', 2023, ['Comédia', 'Aventura'], 95, 'Três amigos fogem da rotina e acabam no meio de uma confusão enorme.'),
  m(1014, 'Entre Dois Rios', 2019, ['Drama'], 133, 'Uma cidadezinha dividida pelas águas reencontra o que tinha perdido.'),
  m(1015, 'Sinal Perdido', 2025, ['Ficção científica', 'Mistério'], 119, 'Um rádio amador capta uma mensagem que não deveria existir.'),
  m(1016, 'O Banquete', 2022, ['Comédia', 'Romance'], 100, 'Um jantar de família reúne ex-namorados e muitas verdades escondidas.'),
  m(1017, 'Vento Sul', 2020, ['Ação', 'Drama'], 113, 'Um velho piloto aceita a última missão para salvar a própria vila.'),
  m(1018, 'Lanterna Azul', 2024, ['Fantasia', 'Comédia'], 92, 'Uma lanterna mágica atrapalha e ajuda uma família bem confusa.'),

  s(2001, 'Linha do Horizonte', 2023, ['Drama', 'Aventura'], 48, 'Uma tripulação cruza o oceano atrás de um recomeço.'),
  s(2002, 'Os Plantonistas', 2022, ['Drama'], 45, 'Noites longas e decisões difíceis em um pequeno hospital.'),
  s(2003, 'Território Neutro', 2024, ['Suspense', 'Ação'], 52, 'Negociadores tentam manter a paz numa fronteira em crise.'),
  s(2004, 'Casa de Praia', 2021, ['Comédia', 'Romance'], 30, 'Amigos dividem uma casa de veraneio e todos os problemas que vêm junto.'),
  s(2005, 'Frequência Zero', 2025, ['Ficção científica', 'Mistério'], 50, 'Um sinal estranho conecta pessoas em cidades diferentes.'),
  s(2006, 'A Oficina', 2020, ['Comédia'], 28, 'Uma oficina mecânica de bairro e seus clientes inesquecíveis.'),
  s(2007, 'Reino de Cinzas', 2023, ['Fantasia', 'Aventura'], 55, 'Herdeiros de um reino destruído lutam para reconstruí-lo.'),
  s(2008, 'Dossiê Aurora', 2022, ['Suspense', 'Mistério'], 47, 'Uma jornalista segue pistas de um caso arquivado há vinte anos.'),
  s(2009, 'Vizinhos de Porta', 2024, ['Comédia', 'Drama'], 32, 'Seis vizinhos, um prédio e muitas histórias cruzadas.'),
  s(2010, 'Rastros no Gelo', 2021, ['Aventura', 'Suspense'], 49, 'Uma expedição polar encontra sinais de quem esteve ali antes.'),
  s(2011, 'Estação Júpiter', 2025, ['Ficção científica', 'Drama'], 53, 'A rotina de uma estação espacial testa os limites da tripulação.'),
  s(2012, 'Cozinha em Chamas', 2023, ['Drama', 'Comédia'], 40, 'Um restaurante prestes a fechar tenta uma última temporada.'),
]

const FILLER = [
  'Uma história sobre escolhas, coragem e o que realmente importa.',
  'Entre reviravoltas e momentos de humor, nada é o que parece.',
  'Uma produção fictícia criada para demonstrar a interface.',
]

const EP_NAMES = [
  'O começo', 'A chegada', 'Segredos', 'Ponto de partida', 'Sem volta', 'A promessa', 'Notícias do porto',
  'Duas versões', 'A grande mudança', 'Entre amigos', 'Luz no fim', 'O reencontro', 'Tempestade', 'A decisão',
  'Caminhos cruzados', 'O preço', 'Maré baixa', 'Hora da verdade', 'Último aviso', 'Despedida',
]

const FIRST_NAMES = ['Atriz de Teste', 'Ator de Teste', 'Artista Exemplo', 'Intérprete Fictício', 'Convidada Especial']
const CHARACTERS = ['Capitã', 'Mestre', 'Detetive', 'Vizinha', 'Piloto', 'Cozinheiro', 'Guardião', 'Jornalista']

function itemOf(seed: Seed): Item {
  return {
    id: seed.id,
    type: seed.type,
    title: seed.title,
    year: seed.year,
    poster: posterArt(seed.id, seed.title),
    backdrop: backdropArt(seed.id),
    overview: seed.hook + ' ' + FILLER[seed.id % FILLER.length],
    rating: Math.round((6 + ((seed.id * 7) % 35) / 10) * 10) / 10,
  }
}

const ITEMS: Item[] = SEEDS.map(itemOf)

function seedOf(type: MediaType, id: number): Seed | null {
  for (let i = 0; i < SEEDS.length; i++) {
    if (SEEDS[i].id === id && SEEDS[i].type === type) return SEEDS[i]
  }
  return null
}

export function seasonCount(id: number): number {
  return 1 + (id % 4)
}

export function episodeCount(id: number, season: number): number {
  return 6 + ((id + season) % 5)
}

export function allItems(): Item[] {
  return ITEMS.slice()
}

export function itemById(type: MediaType, id: number): Item | null {
  for (let i = 0; i < ITEMS.length; i++) {
    if (ITEMS[i].id === id && ITEMS[i].type === type) return ITEMS[i]
  }
  return null
}

export function detailOf(type: MediaType, id: number): ItemDetail | null {
  const seed = seedOf(type, id)
  const item = itemById(type, id)
  if (!seed || !item) return null
  const cast: CastMember[] = []
  for (let i = 0; i < 4; i++) {
    cast.push({
      name: FIRST_NAMES[(id + i) % FIRST_NAMES.length] + ' ' + (i + 1),
      character: CHARACTERS[(id + i * 3) % CHARACTERS.length],
    })
  }
  const d: ItemDetail = {
    id: item.id,
    type: item.type,
    title: item.title,
    year: item.year,
    poster: item.poster,
    backdrop: item.backdrop,
    overview: item.overview,
    rating: item.rating,
    original_title: item.title,
    runtime_min: seed.runtime,
    genres: seed.genres.slice(),
    cast,
  }
  if (type === 'tv') {
    d.seasons = []
    for (let n = 1; n <= seasonCount(id); n++) {
      d.seasons.push({ number: n, name: 'Temporada ' + n, episode_count: episodeCount(id, n) })
    }
  }
  return d
}

export function seasonOf(id: number, n: number): SeasonDetail | null {
  const seed = seedOf('tv', id)
  if (!seed || n < 1 || n > seasonCount(id)) return null
  const eps: Episode[] = []
  const total = episodeCount(id, n)
  for (let e = 1; e <= total; e++) {
    const name = EP_NAMES[(e * 3 + n * 5 + id) % EP_NAMES.length]
    eps.push({
      number: e,
      name,
      overview:
        'Neste episódio, a história de ' + seed.title + ' ganha um novo rumo. ' +
        FILLER[(id + e) % FILLER.length],
      still: stillArt(id * 100 + n * 10 + e, 'T' + n + ' E' + e),
      runtime_min: seed.runtime - 3 + ((e * 7) % 8),
      air_date: seed.year + n - 1 + '-' + (e < 10 ? '0' + e : String(e > 12 ? e - 12 : e)) + '-15',
    })
  }
  return { number: n, name: 'Temporada ' + n, episodes: eps }
}

function norm(t: string): string {
  const lower = t.toLowerCase()
  return typeof lower.normalize === 'function' ? lower.normalize('NFD').replace(/[̀-ͯ]/g, '') : lower
}

export function searchItems(q: string, type: 'all' | MediaType): Item[] {
  const needle = norm(q.trim())
  if (!needle) return []
  const out: Item[] = []
  for (let i = 0; i < SEEDS.length; i++) {
    const seed = SEEDS[i]
    if (type !== 'all' && seed.type !== type) continue
    const hay = norm(seed.title + ' ' + seed.genres.join(' '))
    if (hay.indexOf(needle) >= 0) out.push(ITEMS[i])
  }
  return out
}

export function homeOf(): Home {
  const trending: Item[] = []
  for (let i = 0; i < ITEMS.length; i++) {
    if ((i * 7) % 3 !== 1) trending.push(ITEMS[i])
  }
  const movies = ITEMS.filter((x) => x.type === 'movie')
  const shows = ITEMS.filter((x) => x.type === 'tv')
  const rows: HomeRow[] = [
    { id: 'trending', title: 'Em alta', items: trending.slice(0, 14) },
    { id: 'movies', title: 'Filmes populares', items: movies.slice(0, 14) },
    { id: 'shows', title: 'Séries populares', items: shows },
  ]
  const genres = ['Ação', 'Comédia', 'Drama', 'Ficção científica', 'Aventura', 'Suspense']
  for (let g = 0; g < genres.length; g++) {
    const list: Item[] = []
    for (let i = 0; i < SEEDS.length; i++) {
      if (SEEDS[i].genres.indexOf(genres[g]) >= 0) list.push(ITEMS[i])
    }
    if (list.length > 0) rows.push({ id: 'genre-' + g, title: genres[g], items: list })
  }
  const hero = itemById('movie', 1004) || ITEMS[0]
  return { hero, rows }
}
