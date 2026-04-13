-- Enable TimescaleDB (production)
-- For local dev, this runs as plain PostgreSQL.

-- Enable UUID extension (optional, for future use)
CREATE EXTENSION IF NOT EXISTS "uuid-ossp";

-- Items table
CREATE TABLE IF NOT EXISTS items (
    id          BIGINT PRIMARY KEY,
    name        TEXT NOT NULL,
    type        TEXT,
    icon_url    TEXT,
    ge_limit    BIGINT,
    wiki_url    TEXT,
    is_members  BOOLEAN DEFAULT true
);

-- Price snapshots
CREATE TABLE IF NOT EXISTS price_snapshots (
    time        TIMESTAMPTZ NOT NULL,
    item_id     BIGINT NOT NULL REFERENCES items(id),
    buy_price   BIGINT,
    sell_price  BIGINT,
    high_price  BIGINT,
    low_price   BIGINT,
    avg_price   BIGINT,
    volume      BIGINT DEFAULT 0,
    PRIMARY KEY (time, item_id)
);

-- Index for latest-price queries
CREATE INDEX IF NOT EXISTS idx_price_snapshots_item_time
    ON price_snapshots (item_id, time DESC);

-- Own trades
CREATE TABLE IF NOT EXISTS own_trades (
    id              BIGSERIAL PRIMARY KEY,
    item_id         BIGINT NOT NULL REFERENCES items(id),
    side            TEXT NOT NULL CHECK (side IN ('BUY', 'SELL')),
    price           BIGINT NOT NULL,
    quantity        BIGINT NOT NULL,
    executed_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    profit          BIGINT,
    notes           TEXT
);

CREATE INDEX IF NOT EXISTS idx_own_trades_item
    ON own_trades (item_id);
CREATE INDEX IF NOT EXISTS idx_own_trades_executed
    ON own_trades (executed_at DESC);

-- News posts
CREATE TABLE IF NOT EXISTS news_posts (
    id          SERIAL PRIMARY KEY,
    source      TEXT NOT NULL CHECK (source IN ('official', 'wiki', 'reddit')),
    title       TEXT NOT NULL,
    url         TEXT UNIQUE NOT NULL,
    body        TEXT,
    posted_at   TIMESTAMPTZ,
    impact      JSONB,
    created_at  TIMESTAMPTZ DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_news_posts_posted
    ON news_posts (posted_at DESC);

-- Portfolio snapshots
CREATE TABLE IF NOT EXISTS portfolio_snapshots (
    id          BIGSERIAL PRIMARY KEY,
    time        TIMESTAMPTZ NOT NULL DEFAULT now(),
    total_value BIGINT NOT NULL,
    gp_invested BIGINT NOT NULL,
    realized_pnl BIGINT NOT NULL,
    item_values JSONB
);

CREATE INDEX IF NOT EXISTS idx_portfolio_snapshots_time
    ON portfolio_snapshots (time DESC);

-- Arbitrage opportunities
CREATE TABLE IF NOT EXISTS arbitrage_opportunities (
    id          BIGSERIAL PRIMARY KEY,
    item_id     BIGINT NOT NULL REFERENCES items(id),
    buy_from    TEXT NOT NULL CHECK (buy_from IN ('GE', 'SHOP')),
    sell_to     TEXT NOT NULL CHECK (sell_to IN ('GE', 'SHOP')),
    buy_price   BIGINT NOT NULL,
    sell_price  BIGINT NOT NULL,
    margin_pct  FLOAT NOT NULL,
    volume_est  BIGINT,
    detected_at TIMESTAMPTZ DEFAULT now(),
    expires_at  TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_arbitrage_margin
    ON arbitrage_opportunities (margin_pct DESC);

-- Processing recipes
CREATE TABLE IF NOT EXISTS recipes (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT UNIQUE NOT NULL,
    source      TEXT NOT NULL CHECK (source IN ('wiki', 'manual')),
    inputs      JSONB NOT NULL,
    outputs     JSONB NOT NULL,
    base_item_id BIGINT REFERENCES items(id)
);

-- Insert default processing recipes
INSERT INTO recipes (name, source, inputs, outputs) VALUES
    ('Steel bar', 'manual', '[{"item_id": 440, "qty": 1}, {"item_id": 453, "qty": 2}]', '[{"item_id": 6703, "qty": 1}]'),
    ('Gold bar', 'manual', '[{"item_id": 445, "qty": 1}]', '[{"item_id": 2357, "qty": 1}]'),
    ('Cannonball', 'manual', '[{"item_id": 6703, "qty": 1}]', '[{"item_id": 2, "qty": 10}]'),
    ('Mithril bar', 'manual', '[{"item_id": 447, "qty": 1}, {"item_id": 453, "qty": 4}]', '[{"item_id": 4539, "qty": 1}]'),
    ('Adamant bar', 'manual', '[{"item_id": 449, "qty": 1}, {"item_id": 453, "qty": 6}]', '[{"item_id": 4541, "qty": 1}]'),
    ('Super attack (unf)', 'manual', '[{"item_id": 4698, "qty": 1}, {"item_id": 2428, "qty": 1}]', '[{"item_id": 2436, "qty": 1}]'),
    ('Super strength (unf)', 'manual', '[{"item_id": 4732, "qty": 1}, {"item_id": 2428, "qty": 1}]', '[{"item_id": 4740, "qty": 1}]')
ON CONFLICT (name) DO NOTHING;
