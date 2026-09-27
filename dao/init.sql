-- ============================================================
-- 次世代フリマアプリ DBスキーマ (PostgreSQL / Cloud SQL)
-- GORMのAutoMigrateでも生成されるが、Cloud SQL上で手動適用する場合や
-- インデックス設計を明示的にレビューするためにも用意している。
-- ============================================================

CREATE TABLE IF NOT EXISTS users (
    id              BIGSERIAL PRIMARY KEY,
    firebase_uid    VARCHAR(128) NOT NULL UNIQUE,
    email           VARCHAR(255) NOT NULL UNIQUE,
    name            VARCHAR(100) NOT NULL,
    avatar_url      VARCHAR(512),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_login_at   TIMESTAMPTZ,
    last_active_at  TIMESTAMPTZ
);

CREATE TABLE IF NOT EXISTS products (
    id              BIGSERIAL PRIMARY KEY,
    seller_id       BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title           VARCHAR(200) NOT NULL,
    description     TEXT,
    price           INTEGER NOT NULL CHECK (price >= 0),
    category        VARCHAR(50),
    condition       VARCHAR(50),
    image_url       VARCHAR(512),
    status          VARCHAR(20) NOT NULL DEFAULT 'on_sale',
    is_flagged      BOOLEAN NOT NULL DEFAULT false,
    like_count      INTEGER NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- 一覧取得・検索のパフォーマンス向上のためのインデックス
CREATE INDEX IF NOT EXISTS idx_products_seller_id   ON products (seller_id);
CREATE INDEX IF NOT EXISTS idx_products_category    ON products (category);
CREATE INDEX IF NOT EXISTS idx_products_status      ON products (status);
CREATE INDEX IF NOT EXISTS idx_products_is_flagged  ON products (is_flagged);
CREATE INDEX IF NOT EXISTS idx_products_created_at  ON products (created_at DESC);
-- カテゴリ×ステータスの複合検索(一覧画面の主要クエリ)を高速化
CREATE INDEX IF NOT EXISTS idx_products_status_category ON products (status, category);
-- キーワード検索(LIKE '%...%')向けのtrigramインデックス (pg_trgm拡張が必要)
CREATE EXTENSION IF NOT EXISTS pg_trgm;
CREATE INDEX IF NOT EXISTS idx_products_title_trgm ON products USING gin (title gin_trgm_ops);

CREATE TABLE IF NOT EXISTS purchases (
    id                  BIGSERIAL PRIMARY KEY,
    product_id          BIGINT NOT NULL UNIQUE REFERENCES products(id) ON DELETE CASCADE,
    buyer_id            BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status              VARCHAR(20) NOT NULL DEFAULT 'completed',
    shipping_address    VARCHAR(512),
    purchased_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_purchases_buyer_id ON purchases (buyer_id);

CREATE TABLE IF NOT EXISTS messages (
    id              BIGSERIAL PRIMARY KEY,
    product_id      BIGINT REFERENCES products(id) ON DELETE SET NULL,
    sender_id       BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    receiver_id     BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    content         TEXT NOT NULL,
    is_read         BOOLEAN NOT NULL DEFAULT false,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_messages_sender_id   ON messages (sender_id);
CREATE INDEX IF NOT EXISTS idx_messages_receiver_id ON messages (receiver_id);
CREATE INDEX IF NOT EXISTS idx_messages_created_at  ON messages (created_at);
-- 会話履歴取得(2者間のやりとり)を高速化する複合インデックス
CREATE INDEX IF NOT EXISTS idx_messages_conversation ON messages (sender_id, receiver_id, created_at);

CREATE TABLE IF NOT EXISTS likes (
    id              BIGSERIAL PRIMARY KEY,
    user_id         BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    product_id      BIGINT NOT NULL REFERENCES products(id) ON DELETE CASCADE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (user_id, product_id)
);

CREATE INDEX IF NOT EXISTS idx_likes_product_id ON likes (product_id);
