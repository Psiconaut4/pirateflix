// Lógica de idioma e escolha automática de legenda. Sem DOM: roda no navegador (global SubLogic)
// e no Node (testes: sublogic.test.js).
(function (root) {
  // Códigos vindos de arquivos (ISO 639-2: por, eng) e de nomes de arquivo (pt, pt-br, en).
  const ALIAS = {
    por: 'pt', pob: 'pt', ptbr: 'pt', eng: 'en', spa: 'es', ger: 'de', deu: 'de', fre: 'fr', fra: 'fr',
    ita: 'it', dut: 'nl', nld: 'nl', rus: 'ru', jpn: 'ja', kor: 'ko', chi: 'zh', zho: 'zh',
    swe: 'sv', dan: 'da', fin: 'fi', nor: 'no', nob: 'no', pol: 'pl',
  };
  const LABEL = {
    pt: 'Português', en: 'Inglês', es: 'Espanhol', de: 'Alemão', fr: 'Francês', it: 'Italiano',
    nl: 'Holandês', ru: 'Russo', ja: 'Japonês', ko: 'Coreano', zh: 'Chinês', sv: 'Sueco',
    da: 'Dinamarquês', fi: 'Finlandês', no: 'Norueguês', pl: 'Polonês',
  };

  // canon: "por", "pt", "pt-BR", "PT_br" -> "pt"; "eng" -> "en"; desconhecido -> o próprio código.
  function canon(code) {
    if (!code) return '';
    const c = String(code).toLowerCase().trim();
    return ALIAS[c] || ALIAS[c.split(/[-_]/)[0]] || c.split(/[-_]/)[0];
  }
  function label(code) {
    const c = canon(code);
    return c ? (LABEL[c] || c) : 'Idioma não informado';
  }

  const isForced = t => /forced|for[çc]ad/i.test(t || '');
  const isBrazilian = t => /bra[sz]il|pt-?br/i.test(t || '');

  // buildOptions junta legendas em arquivo (external: {index, lang, path}) e embutidas
  // (embedded: {index, lang, title}). Ordem: arquivos antes das embutidas (são instantâneas, as
  // embutidas exigem extração); dentro de cada grupo, pt, en e depois os demais por idioma.
  function buildOptions(external, embedded) {
    const mk = (kind, s) => {
      const name = kind === 'ext' ? String(s.path || '').split('/').pop() : s.title;
      const lang = canon(s.lang);
      return {
        value: kind + ':' + s.index, kind, id: s.index, lang, title: s.title || '', forced: isForced(s.title || s.path),
        text: label(s.lang) + (name ? ' · ' + name : '') + (kind === 'ext' ? ' (arquivo)' : ' (embutida, exige extração)'),
      };
    };
    const rank = l => (l === 'pt' ? 0 : l === 'en' ? 1 : 2);
    const sortGroup = list => list.sort((a, b) => rank(a.lang) - rank(b.lang) || a.lang.localeCompare(b.lang) || a.id - b.id);
    return [
      ...sortGroup((external || []).map(s => mk('ext', s))),
      ...sortGroup((embedded || []).map(s => mk('emb', s))),
    ];
  }

  // Entre faixas do mesmo idioma: tira as "forçadas" (só traduzem trechos estrangeiros) e, para o
  // português, prefere a marcada como brasileira. Preserva a ordem (arquivo antes de embutida).
  function pickBest(list, lang) {
    if (!list.length) return undefined;
    const full = list.filter(o => !o.forced);
    const pool = full.length ? full : list;
    if (lang === 'pt') {
      const br = pool.find(o => isBrazilian(o.title));
      if (br) return br;
    }
    return pool[0];
  }

  // autoPick decide a legenda automática a partir do áudio REAL do arquivo:
  //  1) áudio já em português -> sem legenda; 2) senão, português; 3) senão, inglês (se o áudio não
  //  for inglês); 4) senão, nenhuma. Devolve { option, reason } (reason sempre explica a decisão).
  function autoPick(audioLangs, options) {
    const aud = new Set((audioLangs || []).map(canon).filter(Boolean));
    const of = lang => (options || []).filter(o => o.lang === lang);
    if (aud.has('pt')) return { option: null, reason: 'o áudio já está em português' };
    const pt = pickBest(of('pt'), 'pt');
    if (pt) return { option: pt, reason: aud.size ? 'áudio em ' + [...aud].map(label).join('/') + ' -> legenda em português' : 'idioma do áudio desconhecido -> legenda em português' };
    if (!aud.has('en')) {
      const en = pickBest(of('en'), 'en');
      if (en) return { option: en, reason: 'sem legenda em português -> usando inglês' };
    }
    if (!(options || []).length) return { option: null, reason: 'o arquivo não tem legendas' };
    return { option: null, reason: aud.has('en') ? 'sem legenda em português e o áudio já está em inglês' : 'sem legenda em português nem em inglês' };
  }

  const api = { canon, label, buildOptions, autoPick, pickBest };
  if (typeof module !== 'undefined' && module.exports) module.exports = api; else root.SubLogic = api;
})(typeof window !== 'undefined' ? window : globalThis);
