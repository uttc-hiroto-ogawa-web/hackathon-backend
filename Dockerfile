# <<Build stage>>
FROM golang:1.27 AS builder

WORKDIR /app

# 依存関係を先にコピー
COPY go.mod go.sum ./
RUN go mod download

# ソースコードをコピー
COPY . .

# Goアプリケーションをビルド
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -o server .


# <<Run stage>>
FROM debian:bookworm-slim

WORKDIR /app

# ビルドしたバイナリをコピー
COPY --from=builder /app/server .

# Cloud Run が使用するポート
ENV PORT=8080

EXPOSE 8080

# アプリケーション起動
CMD ["./server"]