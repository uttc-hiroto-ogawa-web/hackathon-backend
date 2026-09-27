# flea-market-app / backend

Go (Gin) + レイヤードアーキテクチャで実装したフリマアプリのバックエンドAPI。

## レイヤー構成

```
controller/  … Ginハンドラ。リクエスト/レスポンスの変換のみを担当
usecase/     … ビジネスロジック(バリデーション、トランザクション制御、Gemini連携)
dao/         … GORMによるDBアクセス(SQLインジェクション対策としてプレースホルダを徹底)
model/       … GORMエンティティ定義
middleware/  … 認証(Firebase)、CORS、CSRF、セキュリティヘッダ
config/      … 環境変数の読み込み
router/      … 全レイヤーのDIとルーティング定義
ai/          … Gemini APIクライアント(REST直叩き)
```

依存の向き: `controller -> usecase -> dao -> model`。逆方向の依存はしない。

## セットアップ

```bash
cd backend
cp .env.example .env   # 値を環境に合わせて編集
go mod tidy             # go.sumを生成(このリポジトリにはネットワーク制約上go.sumを同梱していません)
go run main.go
```

Firebase Authenticationのサービスアカウントキー、Gemini APIキー、Cloud SQL接続情報を `.env` に設定してください。

## 主な実装済み機能

- ユーザー登録・認証: Firebase IDトークン検証 + アプリDBへのプロビジョニング(`POST /api/users/sync`)
- 商品出品・検索・詳細・編集・削除: `/api/products`
- いいね機能: `POST/DELETE /api/products/:id/like`
- 購入フロー(決済API連携なし、行ロックで二重購入防止): `POST /api/products/:id/purchase`
- DM機能: `/api/messages`
- Gemini API連携: 商品説明自動生成 / 質問応答 / 画像とキャプションの関係性分析 / 不適切コンテンツ自動検出(出品時にバックグラウンドでモデレーション)
- セキュリティ: CORS許可オリジン限定、CSRFダブルサブミットクッキー、セキュリティヘッダ、SQLインジェクション対策(GORMプレースホルダ)、XSS対策(入力エスケープ)、非アクティブ時の自動ログアウト

## デプロイ

- バックエンド: Cloud Run (`Dockerfile` 参照。`$PORT` を利用)
- DB: Cloud SQL (PostgreSQL)。Unixソケット接続する場合は `.env` の `DB_SOCKET_PATH` を設定
- `dao/init.sql` はインデックス設計を含む参照用スキーマ(GORMのAutoMigrateと併用可)

## テスト

```bash
go test ./...
```
