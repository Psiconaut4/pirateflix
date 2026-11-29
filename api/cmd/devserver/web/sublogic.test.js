// Rodar: node --test api/cmd/devserver/web/
const test = require('node:test');
const assert = require('node:assert/strict');
const { canon, label, buildOptions, autoPick } = require('./sublogic.js');

test('canon normaliza códigos de arquivo e de nome', () => {
  for (const c of ['por', 'pt', 'pt-BR', 'PT_br', 'ptbr', 'pob']) assert.equal(canon(c), 'pt', c);
  for (const c of ['eng', 'en', 'EN']) assert.equal(canon(c), 'en', c);
  assert.equal(canon('ger'), 'de');
  assert.equal(canon('fre'), 'fr');
  assert.equal(canon(''), '');
  assert.equal(canon(undefined), '');
  assert.equal(canon('xyz'), 'xyz');
  assert.equal(label('por'), 'Português');
  assert.equal(label(''), 'Idioma não informado');
});

// Faixas do Sintel (MKV real): áudio eng + 11 legendas embutidas, inclusive por.
const sintelEmb = ['eng', 'ger', 'spa', 'fre', 'ita', 'por', 'dut', 'swe', 'dan', 'fin', 'nor']
  .map((lang, i) => ({ index: i + 2, lang }));

test('áudio em inglês + legenda embutida em português -> escolhe português', () => {
  const opts = buildOptions([], sintelEmb);
  const r = autoPick(['eng'], opts);
  assert.equal(r.option.lang, 'pt');
  assert.equal(r.option.kind, 'emb');
  assert.equal(r.option.id, 7); // a faixa "por" é o stream 7
  assert.match(r.reason, /português/);
});

test('áudio já em português -> sem legenda', () => {
  const r = autoPick(['por', 'eng'], buildOptions([], sintelEmb));
  assert.equal(r.option, null);
  assert.match(r.reason, /já está em português/);
});

test('sem português: usa inglês se o áudio NÃO for inglês', () => {
  const opts = buildOptions([], [{ index: 2, lang: 'eng' }, { index: 3, lang: 'ger' }]);
  assert.equal(autoPick(['jpn'], opts).option.lang, 'en');
  // áudio em inglês e só legenda em inglês: não faz sentido ligar
  const r = autoPick(['eng'], opts);
  assert.equal(r.option, null);
  assert.match(r.reason, /áudio já está em inglês/);
});

test('idioma do áudio desconhecido -> tenta português', () => {
  const r = autoPick([], buildOptions([], [{ index: 5, lang: 'por' }]));
  assert.equal(r.option.lang, 'pt');
  assert.match(r.reason, /desconhecido/);
});

test('arquivo de legenda tem prioridade sobre embutida do mesmo idioma', () => {
  const ext = [{ index: 9, lang: 'pt-br', path: 'Filme/Filme.pt-BR.srt' }];
  const emb = [{ index: 2, lang: 'por' }];
  const opts = buildOptions(ext, emb);
  assert.equal(opts[0].kind, 'ext'); // arquivos primeiro
  const r = autoPick(['eng'], opts);
  assert.equal(r.option.kind, 'ext');
  assert.equal(r.option.id, 9);
});

test('evita legenda "forçada" e prefere a brasileira', () => {
  const emb = [
    { index: 2, lang: 'por', title: 'Forced' },
    { index: 3, lang: 'por', title: 'European' },
    { index: 4, lang: 'por', title: 'Brazilian' },
  ];
  const r = autoPick(['eng'], buildOptions([], emb));
  assert.equal(r.option.id, 4);

  const onlyForced = autoPick(['eng'], buildOptions([], [{ index: 2, lang: 'por', title: 'forçada' }]));
  assert.equal(onlyForced.option.id, 2, 'se só há forçada, usa mesmo assim');
});

test('sem legendas -> nenhuma, com motivo', () => {
  const r = autoPick(['eng'], buildOptions([], []));
  assert.equal(r.option, null);
  assert.match(r.reason, /não tem legendas/);
});

test('ordem das opções: arquivos antes; dentro do grupo pt, en, demais', () => {
  const opts = buildOptions(
    [{ index: 1, lang: 'es', path: 'a.es.srt' }, { index: 2, lang: 'en', path: 'a.en.srt' }, { index: 3, lang: 'pt', path: 'a.pt.srt' }],
    [{ index: 5, lang: 'ger' }, { index: 6, lang: 'por' }]);
  assert.deepEqual(opts.map(o => o.value), ['ext:3', 'ext:2', 'ext:1', 'emb:6', 'emb:5']);
  assert.match(opts[0].text, /Português · a\.pt\.srt \(arquivo\)/);
  assert.match(opts[3].text, /embutida/);
});
