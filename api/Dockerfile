# Módulo api do Pirateflix. Um único build gera os binários:
#   - api        : o SERVIÇO HTTP (ENTRYPOINT desta imagem; docker-compose, serviço "api")
#   - sources    : CLI de teste da busca de fontes (serviço "sources", profile "tools", com entrypoint próprio)
#   - devserver  : servidor de teste no navegador (serviço "devserver", profile "dev", com entrypoint próprio)
ARG GO_VERSION=1.27

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
COPY . .
# Não há go.sum no repositório (e não há Go na máquina do admin): as dependências (pgx e
# golang.org/x/crypto) são resolvidas aqui, no build. Isto exige acesso de rede durante o build.
# (os testes em Node, *.test.js, ficam fora dos binários: só web/index.html e web/sublogic.js do devserver são embutidos)
RUN go mod tidy \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/sources ./cmd/sources \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/devserver ./cmd/devserver

FROM alpine:3
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app
COPY --from=build /out/api /usr/local/bin/api
COPY --from=build /out/sources /usr/local/bin/sources
COPY --from=build /out/devserver /usr/local/bin/devserver
USER app
ENV ADDR=:8080
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]
