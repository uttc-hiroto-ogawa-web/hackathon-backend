# ---- Build stage ----
FROM golang:1.27.1 AS builder

WORKDIR /app

# 依存関係を先にコピーしてレイヤーキャッシュを効かせる
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Cloud Run(linux/amd64)向けに静的リンクでビルド
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /app/server .

# ---- Run stage ----
FROM alpine:3.19

RUN apk add --no-cache ca-certificates

WORKDIR /app
COPY --from=builder /app/server .
COPY --from=builder /app/dao/init.sql ./dao/init.sql

# Cloud Runは$PORT環境変数でリッスンポートを指定する(デフォルト8080)
ENV PORT=8080
EXPOSE 8080

ENTRYPOINT ["/app/server"]
