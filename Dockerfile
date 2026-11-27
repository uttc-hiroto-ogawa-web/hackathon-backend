# ---- Build stage ----
FROM golang:1.27.1 AS builder
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /app/server .

# ---- FFmpeg stage ----
FROM mwader/static-ffmpeg:7.1 AS ffmpeg

# ---- FFmpeg check stage ----
FROM builder AS ffmpeg-check
COPY --from=ffmpeg /ffmpeg /usr/local/bin/ffmpeg
COPY --from=ffmpeg /ffprobe /usr/local/bin/ffprobe
RUN /usr/local/bin/ffmpeg -version && \
    /usr/local/bin/ffprobe -version

# ---- Run stage ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /app/server /server
COPY --from=ffmpeg-check /usr/local/bin/ffmpeg /usr/local/bin/ffmpeg
COPY --from=ffmpeg-check /usr/local/bin/ffprobe /usr/local/bin/ffprobe

#セキュリティのため、nonrootユーザーで実行
USER nonroot:nonroot
ENV GIN_MODE=release
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/server"]