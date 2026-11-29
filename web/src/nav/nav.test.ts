import { describe, expect, it } from 'vitest'
import { pickNext, scrollDelta } from './geometry'
import type { Candidate, Rect } from './geometry'
import { mapKey } from './keys'

function box(left: number, top: number, w: number, h: number): Rect {
  return { left, top, right: left + w, bottom: top + h }
}

// Grade 3 colunas x 2 linhas, itens 100x150, espaço de 20.
function grid(): Candidate<string>[] {
  const out: Candidate<string>[] = []
  for (let r = 0; r < 2; r++) {
    for (let c = 0; c < 3; c++) {
      out.push({ item: r + ':' + c, rect: box(c * 120, r * 170, 100, 150) })
    }
  }
  return out
}

function from(id: string): { rect: Rect; others: Candidate<string>[] } {
  const all = grid()
  const cur = all.filter((x) => x.item === id)[0]
  return { rect: cur.rect, others: all.filter((x) => x.item !== id) }
}

describe('pickNext', () => {
  it('direita e esquerda na mesma linha', () => {
    const f = from('0:1')
    expect(pickNext(f.rect, f.others, 'right')?.item).toBe('0:2')
    expect(pickNext(f.rect, f.others, 'left')?.item).toBe('0:0')
  })
  it('baixo e cima na mesma coluna', () => {
    const a = from('0:1')
    expect(pickNext(a.rect, a.others, 'down')?.item).toBe('1:1')
    const b = from('1:1')
    expect(pickNext(b.rect, b.others, 'up')?.item).toBe('0:1')
  })
  it('sem candidato na direção devolve nulo', () => {
    const f = from('0:2')
    expect(pickNext(f.rect, f.others, 'right')).toBeNull()
    expect(pickNext(f.rect, f.others, 'up')).toBeNull()
  })
  it('prefere o alinhado ao mais próximo desalinhado', () => {
    const cur = box(0, 0, 100, 50)
    const near: Candidate<string> = { item: 'perto', rect: box(300, 0, 100, 50) } // à direita, alinhado
    const off: Candidate<string> = { item: 'torto', rect: box(110, 400, 100, 50) } // mais perto em x, muito abaixo
    expect(pickNext(cur, [off, near], 'right')?.item).toBe('perto')
  })
  it('descendo, escolhe a linha mais próxima e não a de baixo', () => {
    const cur = box(0, 0, 200, 60)
    const row1: Candidate<string> = { item: 'linha1', rect: box(0, 100, 150, 200) }
    const row2: Candidate<string> = { item: 'linha2', rect: box(0, 400, 150, 200) }
    expect(pickNext(cur, [row2, row1], 'down')?.item).toBe('linha1')
  })
  it('descendo de um botão largo para fileira de cartões escolhe o mais centralizado', () => {
    const cur = box(100, 0, 200, 50) // centro x = 200
    const cards: Candidate<string>[] = []
    for (let i = 0; i < 6; i++) cards.push({ item: 'c' + i, rect: box(i * 110, 100, 100, 150) })
    // c1 (110..210, centro 160) e c2 (220..320, centro 270): ambos sobrepõem; c1 está mais perto de 200
    expect(pickNext(cur, cards, 'down')?.item).toBe('c1')
  })
  it('empate: vale a ordem da lista', () => {
    const cur = box(100, 0, 100, 100)
    const a: Candidate<string> = { item: 'a', rect: box(0, 200, 100, 100) }
    const b: Candidate<string> = { item: 'b', rect: box(200, 200, 100, 100) }
    expect(pickNext(cur, [a, b], 'down')?.item).toBe('a')
  })
})

describe('scrollDelta', () => {
  it('dentro da janela: não rola', () => {
    expect(scrollDelta(100, 200, 0, 720, 36)).toBe(0)
  })
  it('abaixo: rola até caber com a margem', () => {
    expect(scrollDelta(600, 700, 0, 720, 36)).toBe(700 - (720 - 36))
  })
  it('acima: rola para trás', () => {
    expect(scrollDelta(10, 110, 0, 720, 36)).toBe(10 - 36)
  })
  it('maior que a janela: alinha o início', () => {
    expect(scrollDelta(-50, 900, 0, 720, 36)).toBe(-50 - 36)
  })
})

describe('mapKey', () => {
  it('setas e OK por keyCode', () => {
    expect(mapKey({ keyCode: 37 })).toBe('left')
    expect(mapKey({ keyCode: 38 })).toBe('up')
    expect(mapKey({ keyCode: 39 })).toBe('right')
    expect(mapKey({ keyCode: 40 })).toBe('down')
    expect(mapKey({ keyCode: 13 })).toBe('ok')
  })
  it('Voltar de várias TVs', () => {
    expect(mapKey({ keyCode: 10009 })).toBe('back')
    expect(mapKey({ keyCode: 461 })).toBe('back')
    expect(mapKey({ keyCode: 27 })).toBe('back')
    expect(mapKey({ keyCode: 8 })).toBe('back')
  })
  it('usa key quando não há keyCode', () => {
    expect(mapKey({ key: 'ArrowRight' })).toBe('right')
    expect(mapKey({ key: 'Enter' })).toBe('ok')
    expect(mapKey({ key: 'GoBack' })).toBe('back')
  })
  it('tecla desconhecida devolve nulo', () => {
    expect(mapKey({ keyCode: 65, key: 'a' })).toBeNull()
  })
  it('teclas de mídia de play/pausa e avanço', () => {
    expect(mapKey({ keyCode: 415 })).toBe('play')
    expect(mapKey({ keyCode: 19 })).toBe('pause')
    expect(mapKey({ keyCode: 417 })).toBe('forward')
    expect(mapKey({ keyCode: 412 })).toBe('rewind')
  })
})
