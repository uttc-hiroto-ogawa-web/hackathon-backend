# 【重要】動画の短縮には ffmpeg が必要。このDockerfileを使わず古いDockerfileのままデプロイすると、動画の短縮は「利用できません」になる。
FROM golang:1.24 AS build
WORKDIR /src
# go.mod の go ディレクティブが新しい場合は、Goが必要なツールチェーンを自動取得する(GOTOOLCHAIN=auto)
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /server .

# ffmpegを取り込む元。ビルド段階で実際に動くことを確認する(動かないイメージは、デプロイ前にここで失敗させる)
FROM mwader/static-ffmpeg:7.1 AS ffmpeg
FROM build AS ffmpeg-check
COPY --from=ffmpeg /ffmpeg /usr/local/bin/ffmpeg
COPY --from=ffmpeg /ffprobe /usr/local/bin/ffprobe
RUN /usr/local/bin/ffmpeg -version && /usr/local/bin/ffprobe -version

FROM gcr.io/distroless/static-debian12:nonroot
# 非rootユーザー(nonroot)で実行する。書き込み権限の無い最小のイメージ(シェルもパッケージマネージャーも無い)なので、
# 万一アプリが乗っ取られても、ファイル操作・コマンド実行の足場になりにくい。
COPY --from=build /server /server
# 商品動画の短縮に使う ffmpeg / ffprobe(静的ビルド。distrolessにはシェルもパッケージマネージャーも無いので、実行ファイルだけを取り込む)。
# 版は固定する(latest にしない)。更新するときは、移行先の版の動作を確認すること。
COPY --from=ffmpeg-check /usr/local/bin/ffmpeg /usr/local/bin/ffmpeg
COPY --from=ffmpeg-check /usr/local/bin/ffprobe /usr/local/bin/ffprobe
USER nonroot:nonroot
ENV GIN_MODE=release
EXPOSE 8080
CMD ["/server"]
