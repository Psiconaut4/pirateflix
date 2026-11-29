# Pirateflix web

Frontend (Vue 3 + TypeScript + Tailwind CSS 3.4 + Vite). Interface para TV genérica (controle remoto/D-pad) e celular. Contrato com a api: `plan.md`, seção 12.2.

## Rodar em modo demonstração (sem servidor)

```
cd web
npm install
npm run dev
```

Abre em `http://localhost:5173`. O `npm run dev` usa dados fictícios (30 títulos, séries com várias temporadas), um vídeo de exemplo público e legendas geradas localmente. Login de teste: usuário `teste`, senha `teste`. Progresso, lista e preferências ficam no `localStorage` do navegador.

Dicas para testar:
- Versão “incomum” (pede confirmação) e versão que falha (mostra “Tentar de novo”) existem na lista de “Escolher versão” do modo demonstração.
- `?mock=1` liga o modo demonstração e `?mock=0` desliga (fica salvo no navegador).
- `?kb=screen` força o teclado na tela (D-pad) e `?kb=native` força o teclado nativo (celular).
- Teclado de computador: setas, Enter, Esc/Backspace (voltar), Espaço. Funciona igual ao controle remoto.

## Rodar contra a stack real

Com o `docker compose` no ar (o nginx local publica a porta 18000):

```
npm run dev:stack
```

O Vite faz proxy de `/api`, `/stream` e `/subs` para `http://127.0.0.1:18000`. Se o navegador já estiver com o modo demonstração salvo, abra `/?mock=0` uma vez.

## Testar na TV (pelo IP da rede)

1. PC e TV na mesma rede. Descubra o IP do PC (`ipconfig`).
2. `npm run dev` (ou `npm run dev:stack`); o Vite já escuta em todas as interfaces (`host: true`).
3. Libere a porta 5173 no firewall do Windows (rede privada).
4. No navegador da TV, abra `http://IP-DO-PC:5173`.

Para testar o pacote de produção (com o alvo conservador para TV antiga): `npm run build` e `npm run preview` (porta 4173, também em `--host`).

Itens a conferir na TV: foco e setas, botão Voltar do controle, teclado na tela, rolagem com margem de segurança, vídeo e legenda, se o login continua salvo depois de reiniciar a TV.

## Scripts

- `npm run dev`: demonstração.
- `npm run dev:stack`: contra a stack real.
- `npm run build`: checa tipos (`vue-tsc`) e gera `dist/`.
- `npm run typecheck`: só os tipos.
- `npm test`: testes unitários (navegação espacial, formatadores, anterior/próximo episódio).

## Produção

`Dockerfile`: compila com Node 22 e serve `dist` com nginx (`nginx.conf`): fallback de SPA, `/api/` para `api:8080`, `/stream/` e `/subs/` para `streamer:8080` (sem buffer, com Range). O HTTPS fica com o proxy do Coolify.

## Estrutura

- `src/nav/`: navegação espacial própria (geometria, teclas de TV, foco, rolagem, regiões, modais).
- `src/data/`: interface única de dados com a implementação HTTP e a MOCK.
- `src/views/`: Login, Início, Busca, Detalhe, Player, Configurações.
- `src/components/`: peças reutilizáveis (cartões, fileiras, teclado na tela, modais, seletor de versão).
- `src/util/`: formatadores, episódios (anterior/próximo), imagens do TMDB, aparelho.
