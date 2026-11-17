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
    email           VARCHAR(255) NOT NULL,
    username        VARCHAR(10)  NOT NULL DEFAULT '',
    name            VARCHAR(100) NOT NULL DEFAULT '',
    furigana        VARCHAR(100) NOT NULL DEFAULT '',
    age             INT NOT NULL DEFAULT 0,
    address         VARCHAR(255) NOT NULL DEFAULT '',
    avatar_url      VARCHAR(512),
    created_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at      DATETIME(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
                    ON UPDATE CURRENT_TIMESTAMP(6),
    last_login_at   DATETIME(6),
    last_active_at  DATETIME(6),
    sales_seen_at   DATETIME(6),
    deleted_at      DATETIME(6),

    PRIMARY KEY (id),
    UNIQUE KEY uq_users_firebase_uid (firebase_uid),
    INDEX idx_users_email (email)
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
