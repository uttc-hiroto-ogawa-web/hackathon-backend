-- ============================================================
-- 次世代フリマアプリ DBスキーマ
-- MySQL / Cloud SQL
-- 起動時(main.go)に毎回実行されるため、すべて IF NOT EXISTS で冪等にしてある。
-- 注意: 文の区切りはセミコロン。コメント行の中にセミコロンを書かないこと。
-- 既存テーブルへの列追加(users の新規項目など)は main.go の migrateSchema が行う。
-- ============================================================

CREATE TABLE IF NOT EXISTS users (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    firebase_uid    VARCHAR(128) NOT NULL,
    -- 個人情報(email〜address)は、アプリが AES-256-GCM で暗号化した文字列("enc:v1:..." )を保存する。
    -- 暗号文は平文より長いので VARCHAR(512)。年齢も暗号化するため、数値ではなく文字列の列。
    -- 平文は一切保存しない。鍵(DATA_ENCRYPTION_KEY / DATA_HASH_KEY)は環境変数で渡し、このファイルには書かない。
    email           VARCHAR(512) NOT NULL DEFAULT '',
    username        VARCHAR(512) NOT NULL DEFAULT '',
    name            VARCHAR(512) NOT NULL DEFAULT '',
    furigana        VARCHAR(512) NOT NULL DEFAULT '',
    age             VARCHAR(255) NOT NULL DEFAULT '',
    address         VARCHAR(512) NOT NULL DEFAULT '',
    -- 完全一致で探すための鍵つきハッシュ(HMAC-SHA256の16進)。メールアドレス・ユーザー名そのものは入っていない
    email_hash      CHAR(64) NOT NULL DEFAULT '',
    username_hash   CHAR(64) NOT NULL DEFAULT '',
    avatar_url      VARCHAR(512),
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
                    ON UPDATE CURRENT_TIMESTAMP(6),
    last_login_at   DATETIME(6),
    last_active_at  DATETIME(6),
    sales_seen_at   DATETIME(6),
    deleted_at      DATETIME(6),
    status          VARCHAR(20) NOT NULL DEFAULT 'active',
    deleted_by_admin TINYINT(1) NOT NULL DEFAULT 0,

    PRIMARY KEY (id),
    UNIQUE KEY uq_users_firebase_uid (firebase_uid),
    INDEX idx_users_email_hash (email_hash),
    INDEX idx_users_username_hash (username_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


CREATE TABLE IF NOT EXISTS user_avatars (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id         BIGINT UNSIGNED NOT NULL,
    mime_type       VARCHAR(50) NOT NULL,
    data            MEDIUMBLOB NOT NULL,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
                    ON UPDATE CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    UNIQUE KEY uq_user_avatars_user_id (user_id),

    CONSTRAINT fk_user_avatars_user
        FOREIGN KEY (user_id)
        REFERENCES users(id)
        ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


CREATE TABLE IF NOT EXISTS products (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    seller_id       BIGINT UNSIGNED NOT NULL,
    title           VARCHAR(200) NOT NULL,
    description     TEXT,
    price           INT NOT NULL,
    category        VARCHAR(50),
    `condition`     VARCHAR(50),
    image_url       VARCHAR(512),
    has_video       BOOLEAN NOT NULL DEFAULT FALSE,
    status          VARCHAR(20) NOT NULL DEFAULT 'on_sale',
    is_flagged      BOOLEAN NOT NULL DEFAULT FALSE,
    like_count      INT NOT NULL DEFAULT 0,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
                    ON UPDATE CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    CONSTRAINT fk_products_seller
        FOREIGN KEY (seller_id)
        REFERENCES users(id)
        ON DELETE CASCADE,

    INDEX idx_products_seller_id (seller_id),
    INDEX idx_products_category (category),
    INDEX idx_products_status (status),
    INDEX idx_products_is_flagged (is_flagged),
    INDEX idx_products_created_at (created_at),
    INDEX idx_products_status_category (status, category),
    INDEX idx_products_list (is_flagged, status, created_at),
    -- 検索の並べ替え(価格・いいね数)と、出品者ページ・マイページの絞り込み用
    INDEX idx_products_list_price (is_flagged, status, price),
    INDEX idx_products_list_likes (is_flagged, status, like_count),
    INDEX idx_products_seller_list (seller_id, status, created_at),

    CONSTRAINT chk_products_price CHECK (price >= 0)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


CREATE TABLE IF NOT EXISTS product_images (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    product_id      BIGINT UNSIGNED NOT NULL,
    mime_type       VARCHAR(50) NOT NULL,
    data            MEDIUMBLOB NOT NULL,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    UNIQUE KEY uq_product_images_product_id (product_id),

    CONSTRAINT fk_product_images_product
        FOREIGN KEY (product_id)
        REFERENCES products(id)
        ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


CREATE TABLE IF NOT EXISTS purchases (
    id                  BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    product_id          BIGINT UNSIGNED NOT NULL,
    buyer_id            BIGINT UNSIGNED NOT NULL,
    status              VARCHAR(20) NOT NULL DEFAULT 'completed',
    -- 配送先住所(個人情報)。暗号化した文字列を保存する
    shipping_address    VARCHAR(512),
    purchased_at        DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    created_at          DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at          DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
                        ON UPDATE CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    UNIQUE KEY uq_purchases_product_id (product_id),

    CONSTRAINT fk_purchases_product
        FOREIGN KEY (product_id)
        REFERENCES products(id)
        ON DELETE CASCADE,

    CONSTRAINT fk_purchases_buyer
        FOREIGN KEY (buyer_id)
        REFERENCES users(id)
        ON DELETE CASCADE,

    INDEX idx_purchases_buyer_id (buyer_id),
    INDEX idx_purchases_purchased_at (purchased_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


CREATE TABLE IF NOT EXISTS messages (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    product_id      BIGINT UNSIGNED,
    sender_id       BIGINT UNSIGNED NOT NULL,
    receiver_id     BIGINT UNSIGNED NOT NULL,
    content         TEXT NOT NULL,
    is_read         BOOLEAN NOT NULL DEFAULT FALSE,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),

    CONSTRAINT fk_messages_product
        FOREIGN KEY (product_id)
        REFERENCES products(id)
        ON DELETE SET NULL,

    CONSTRAINT fk_messages_sender
        FOREIGN KEY (sender_id)
        REFERENCES users(id)
        ON DELETE CASCADE,

    CONSTRAINT fk_messages_receiver
        FOREIGN KEY (receiver_id)
        REFERENCES users(id)
        ON DELETE CASCADE,

    INDEX idx_messages_sender_id (sender_id),
    INDEX idx_messages_receiver_id (receiver_id),
    INDEX idx_messages_unread (receiver_id, is_read),
    INDEX idx_messages_created_at (created_at),
    INDEX idx_messages_conversation (
        sender_id,
        receiver_id,
        created_at
    )
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


CREATE TABLE IF NOT EXISTS likes (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id         BIGINT UNSIGNED NOT NULL,
    product_id      BIGINT UNSIGNED NOT NULL,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),

    UNIQUE KEY uq_likes_user_product (
        user_id,
        product_id
    ),

    CONSTRAINT fk_likes_user
        FOREIGN KEY (user_id)
        REFERENCES users(id)
        ON DELETE CASCADE,

    CONSTRAINT fk_likes_product
        FOREIGN KEY (product_id)
        REFERENCES products(id)
        ON DELETE CASCADE,

    INDEX idx_likes_product_id (product_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- 商品ごとの価格分布(インターネット上の価格)の分析結果のキャッシュ
CREATE TABLE IF NOT EXISTS price_snapshots (
    id          BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    product_id  BIGINT UNSIGNED NOT NULL,
    result_json MEDIUMTEXT NOT NULL,
    analyzed_at DATETIME(6) NOT NULL,

    PRIMARY KEY (id),
    UNIQUE KEY uq_price_snapshots_product (product_id),

    CONSTRAINT fk_price_snapshots_product
        FOREIGN KEY (product_id)
        REFERENCES products(id)
        ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- AIで10秒に短縮した商品動画(永続保存するのは短縮後の動画だけ。元の動画は保存しない)
CREATE TABLE IF NOT EXISTS product_videos (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    product_id      BIGINT UNSIGNED NOT NULL,
    mime_type       VARCHAR(50) NOT NULL,
    duration_ms     INT NOT NULL,
    size_bytes      INT NOT NULL,
    data            LONGBLOB NOT NULL,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    UNIQUE KEY uq_product_videos_product_id (product_id),

    CONSTRAINT fk_product_videos_product
        FOREIGN KEY (product_id)
        REFERENCES products(id)
        ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- 出品フォームで作成中の、短縮動画の一時保存(出品すると product_videos へ移して削除。期限切れは自動で削除)
-- attempts は、AIへの短縮依頼の回数(最初の1回 + 追加2回 = 最大3回)をサーバー側で数えるためのもの
CREATE TABLE IF NOT EXISTS video_drafts (
    id              VARCHAR(36) NOT NULL,
    user_id         BIGINT UNSIGNED NOT NULL,
    attempts        INT NOT NULL DEFAULT 0,
    start_ms        INT NOT NULL DEFAULT 0,
    duration_ms     INT NOT NULL DEFAULT 0,
    mime_type       VARCHAR(50) NOT NULL DEFAULT '',
    data            LONGBLOB,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
                    ON UPDATE CURRENT_TIMESTAMP(6),
    expires_at      DATETIME(6) NOT NULL,

    PRIMARY KEY (id),
    INDEX idx_video_drafts_user_id (user_id),
    INDEX idx_video_drafts_expires_at (expires_at),

    CONSTRAINT fk_video_drafts_user
        FOREIGN KEY (user_id)
        REFERENCES users(id)
        ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- 商品ページのアクセス記録(アクセス数ランキング用)。同じユーザー・商品・日(日本時間)は1件
CREATE TABLE IF NOT EXISTS product_views (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    product_id      BIGINT UNSIGNED NOT NULL,
    user_id         BIGINT UNSIGNED NOT NULL,
    view_date       DATE NOT NULL,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    UNIQUE KEY uq_product_views_day (product_id, user_id, view_date),
    INDEX idx_product_views_user_id (user_id),

    CONSTRAINT fk_product_views_product
        FOREIGN KEY (product_id)
        REFERENCES products(id)
        ON DELETE CASCADE,
    CONSTRAINT fk_product_views_user
        FOREIGN KEY (user_id)
        REFERENCES users(id)
        ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- ユーザーごと・日ごと(日本時間)のAI利用量(Geminiのトークン数)。1日の利用上限の判定に使う
CREATE TABLE IF NOT EXISTS ai_usage_daily (
    user_id         BIGINT UNSIGNED NOT NULL,
    usage_date      CHAR(10) NOT NULL,
    tokens          BIGINT NOT NULL DEFAULT 0,
    calls           INT NOT NULL DEFAULT 0,
    updated_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (user_id, usage_date),
    INDEX idx_ai_usage_daily_date (usage_date)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- 監査ログ。リクエスト本文・トークン・パスワードは記録しない。ユーザーが退会しても残す(外部キーは付けない)
CREATE TABLE IF NOT EXISTS audit_logs (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    user_id         BIGINT UNSIGNED NULL,
    type            VARCHAR(20) NOT NULL,
    action          VARCHAR(100) NOT NULL,
    category        VARCHAR(20) NOT NULL DEFAULT 'other',
    summary         VARCHAR(100) NOT NULL DEFAULT '',
    status          INT NOT NULL,
    ip              VARCHAR(45) NOT NULL DEFAULT '',
    user_agent      VARCHAR(200) NOT NULL DEFAULT '',
    detail          VARCHAR(255) NOT NULL DEFAULT '',

    PRIMARY KEY (id),
    INDEX idx_audit_logs_created_at (created_at),
    INDEX idx_audit_logs_user_created (user_id, created_at),
    INDEX idx_audit_logs_type_created (type, created_at),
    INDEX idx_audit_logs_category_created (category, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- ===== 管理画面・お知らせ・メンテナンスモード =====

-- 管理者権限。行が無いユーザーは一般ユーザー。operator = 管理運用者(全権限) / viewer = 管理閲覧者(閲覧のみ)
CREATE TABLE IF NOT EXISTS admin_roles (
    user_id         BIGINT UNSIGNED NOT NULL,
    role            VARCHAR(20) NOT NULL,
    granted_by      BIGINT UNSIGNED NULL,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (user_id),
    CONSTRAINT fk_admin_roles_user
        FOREIGN KEY (user_id)
        REFERENCES users(id)
        ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- 運営からのお知らせ。target_type: all(全ユーザー)/ user(特定のユーザー)
CREATE TABLE IF NOT EXISTS notices (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    title           VARCHAR(200) NOT NULL,
    body            TEXT NOT NULL,
    target_type     VARCHAR(10) NOT NULL,
    target_user_id  BIGINT UNSIGNED NULL,
    created_by      BIGINT UNSIGNED NOT NULL,
    send_email      TINYINT(1) NOT NULL DEFAULT 0,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    INDEX idx_notices_target_user (target_user_id),
    INDEX idx_notices_created_at (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


CREATE TABLE IF NOT EXISTS notice_reads (
    notice_id       BIGINT UNSIGNED NOT NULL,
    user_id         BIGINT UNSIGNED NOT NULL,
    read_at         DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (notice_id, user_id),
    INDEX idx_notice_reads_user (user_id),

    CONSTRAINT fk_notice_reads_notice
        FOREIGN KEY (notice_id)
        REFERENCES notices(id)
        ON DELETE CASCADE,
    CONSTRAINT fk_notice_reads_user
        FOREIGN KEY (user_id)
        REFERENCES users(id)
        ON DELETE CASCADE
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- 送信待ちのメール(お知らせ・パスワード再設定・異常検知の通知)。送信が済んだら本文は消す
CREATE TABLE IF NOT EXISTS email_outbox (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    -- 宛先メールアドレス(個人情報)。暗号化した文字列を保存する
    to_email        VARCHAR(512) NOT NULL,
    subject         VARCHAR(255) NOT NULL,
    body            TEXT NOT NULL,
    kind            VARCHAR(20) NOT NULL,
    status          VARCHAR(10) NOT NULL DEFAULT 'pending',
    attempts        INT NOT NULL DEFAULT 0,
    last_error      VARCHAR(255) NULL,
    claimed_at      DATETIME(6) NULL,
    claim_token     VARCHAR(40) NULL,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    sent_at         DATETIME(6) NULL,

    PRIMARY KEY (id),
    INDEX idx_email_outbox_status (status),
    INDEX idx_email_outbox_created_at (created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- サイト全体の設定(メンテナンスモードなど)。key=maintenance の行が無いときは、環境変数 MAINTENANCE_DEFAULT_ON に従う
CREATE TABLE IF NOT EXISTS system_settings (
    `key`           VARCHAR(50) NOT NULL,
    value           TEXT NOT NULL,
    updated_by      BIGINT UNSIGNED NULL,
    updated_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (`key`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- 管理画面のメールコード認証(コードはハッシュだけを保存。使用済み・期限切れは定期的に削除する)
CREATE TABLE IF NOT EXISTS admin_mfa_challenges (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id         BIGINT UNSIGNED NOT NULL,
    code_hash       VARCHAR(64) NOT NULL,
    salt            VARCHAR(32) NOT NULL,
    attempts        INT NOT NULL DEFAULT 0,
    expires_at      DATETIME(6) NOT NULL,
    consumed_at     DATETIME(6) NULL,
    ip              VARCHAR(64) NULL,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    INDEX idx_mfa_user_created (user_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- 管理画面のセッション(トークンはハッシュだけを保存)
CREATE TABLE IF NOT EXISTS admin_sessions (
    id              BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    user_id         BIGINT UNSIGNED NOT NULL,
    token_hash      VARCHAR(64) NOT NULL,
    ip              VARCHAR(64) NULL,
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    last_seen_at    DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    expires_at      DATETIME(6) NOT NULL,
    revoked_at      DATETIME(6) NULL,
    reauth_auth_time BIGINT NOT NULL DEFAULT 0,

    PRIMARY KEY (id),
    UNIQUE KEY uq_admin_sessions_token (token_hash),
    INDEX idx_admin_sessions_user (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;


-- ---- 多言語対応(Phase 15) ----
-- 翻訳ルール(DeepLの用語集・カスタムルール、翻訳しない語、非表示語)
CREATE TABLE IF NOT EXISTS translation_rules (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    kind          VARCHAR(16) NOT NULL,
    lang          VARCHAR(8) NOT NULL,
    source_term   VARCHAR(100) NOT NULL,
    target_term   VARCHAR(300) NOT NULL DEFAULT '',
    created_by    BIGINT UNSIGNED NULL,
    created_at    DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at    DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    INDEX idx_translation_rules_kind (kind, lang)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 自動翻訳を使わないページ(パターン)
CREATE TABLE IF NOT EXISTS translation_no_auto_pages (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    pattern       VARCHAR(100) NOT NULL,
    created_at    DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    UNIQUE KEY uq_no_auto_pattern (pattern)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 人が確認済みの翻訳文(自動翻訳を禁止したページで表示する)
CREATE TABLE IF NOT EXISTS translation_manual (
    id            BIGINT UNSIGNED NOT NULL AUTO_INCREMENT,
    scope         VARCHAR(100) NOT NULL,
    lang          VARCHAR(8) NOT NULL,
    source_hash   CHAR(64) NOT NULL,
    source_text   TEXT NOT NULL,
    translated    TEXT NOT NULL,
    updated_by    BIGINT UNSIGNED NULL,
    created_at    DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at    DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6) ON UPDATE CURRENT_TIMESTAMP(6),

    PRIMARY KEY (id),
    UNIQUE KEY uq_translation_manual (scope, lang, source_hash),
    INDEX idx_translation_manual_lookup (lang, source_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

-- 画面の文言のDeepL翻訳結果の保存(利用者が入力した文章は保存しない)
CREATE TABLE IF NOT EXISTS translation_cache (
    hash          CHAR(64) NOT NULL,
    lang          VARCHAR(8) NOT NULL,
    rules_version BIGINT NOT NULL,
    text          TEXT NOT NULL,
    created_at    DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),

    PRIMARY KEY (hash),
    INDEX idx_translation_cache_version (rules_version)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
