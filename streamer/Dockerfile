# Streamer P4 STREAM (Go + anacrolix/torrent + ffmpeg para legendas/remux).
# A versão do Go acompanha o go.mod; se a tag não existir no registro, ajuste GO_VERSION.
ARG GO_VERSION=1.27

FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/streamer .

FROM alpine:3
RUN apk add --no-cache ffmpeg ca-certificates tzdata \
 && adduser -D -u 10001 app \
 && mkdir /data && chown app /data
COPY --from=build /out/streamer /usr/local/bin/streamer
USER app

# 0.0.0.0 só vale DENTRO do container: o streamer não tem autenticação (ver plan.md, seção 8).
# Quem decide o que é publicado é o docker-compose.yml.
ENV ADDR=0.0.0.0:8080 \
    DATA_DIR=/data \
    P2P_PORT=42069 \
    FFMPEG_PATH=/usr/bin/ffmpeg \
    FFPROBE_PATH=/usr/bin/ffprobe
EXPOSE 8080 42069/tcp 42069/udp
ENTRYPOINT ["/usr/local/bin/streamer"]
