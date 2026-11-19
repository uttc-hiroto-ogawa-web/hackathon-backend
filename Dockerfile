# 既にビルドが通っているDockerfileがあればそちらを使い続けて構わない(コードの変更に依存しない)。
FROM golang:1.24 AS build
WORKDIR /src
# go.mod の go ディレクティブが新しい場合は、Goが必要なツールチェーンを自動取得する(GOTOOLCHAIN=auto)
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /server .

FROM gcr.io/distroless/static-debian12:nonroot
# 非rootユーザー(nonroot)で実行する。書き込み権限の無い最小のイメージ(シェルもパッケージマネージャーも無い)なので、
# 万一アプリが乗っ取られても、ファイル操作・コマンド実行の足場になりにくい。
COPY --from=build /server /server
# 商品動画の短縮に使う ffmpeg / ffprobe(静的ビルド。distrolessにはシェルもパッケージマネージャーも無いので、実行ファイルだけを取り込む)。
# 版は固定する(latest にしない)。更新するときは、移行先の版の動作を確認すること。
COPY --from=mwader/static-ffmpeg:7.1 /ffmpeg /usr/local/bin/ffmpeg
COPY --from=mwader/static-ffmpeg:7.1 /ffprobe /usr/local/bin/ffprobe
USER nonroot:nonroot
ENV GIN_MODE=release
EXPOSE 8080
CMD ["/server"]
