# Kucing OSRS Flipping Tool — Specification

## Goal
A full-featured OSRS Grand Exchange flipping assistant that finds profitable trades, analyzes market-moving news, tracks portfolio value, and gives liquidity-aware flip recommendations. Designed for self-hosting with optional local LLM inference.

---

## Architecture

```
┌─────────────────────────────────────────────────────────────────────┐
│                         OSRS World                                  │
│  RuneLite Plugin (Java) ──── trade events ──→ Go Backend           │
│  - reads GE offer state changes                                     │
│  - sends executed trades (price, qty, item, time)                   │
└──────────────────────┬──────────────────────────────────────────────┘
                       │ HTTPS (WebSocket + REST)
                       v
┌──────────────────────────────────────────────────────────────────────┐
│                    Go Backend (Docker)                                │
│                                                                      │
│  ┌────────────┐  ┌──────────────┐  ┌────────────────────────────┐  │
│  │ GE Scraper │  │ News Scraper  │  │ RuneLite Plugin API        │  │
│  │ (5 min)    │  │ (30 min)      │  │ /api/v1/trades (POST)      │  │
│  └─────┬──────┘  └──────┬───────┘  └──────────┬─────────────────┘  │
│        v                v                      v                      │
│  ┌─────────────────────────────────────────────────────────────┐   │
│  │              PostgreSQL + TimescaleDB                        │   │
│  │  - item_prices (id, item_id, buy, sell, high, low, ts)     │   │
│  │  - news_posts (id, title, body, url, ts)                    │   │
│  │  - trades (id, item_id, qty, price, side, is_own, ts)      │   │
│  │  - processed_items (id, inputs, outputs, source)            │   │
│  │  - price_history (item_id, ts, rolling_vol, avg_price)      │   │
│  │  - daily_volumes (item_id, date, volume)  ← from wiki API   │   │
│  └─────────────────────────────────────────────────────────────┘   │
│                              │                                       │
│  ┌───────────────────────────┼────────────────────────────────┐   │
│  │         Analysis Engines   v                                │   │
│  │  ┌─────────────┐  ┌─────────────────┐  ┌───────────────┐   │   │
│  │  │ Arbitrage  │  │ Processing      │  │ Flip Engine   │   │   │
│  │  │ Engine     │  │ Margins Engine  │  │               │   │   │
│  │  └─────────────┘  └─────────────────┘  └───────────────┘   │   │
│  │  ┌─────────────────────────┐  ┌───────────────────────┐   │   │
│  │  │ News Impact Analyzer    │  │ Portfolio Tracker      │   │   │
│  │  │ (LLM Provider)          │  │                       │   │   │
│  │  └─────────────────────────┘  └───────────────────────┘   │   │
│  └───────────────────────────────────────────────────────────┘   │
│                              │                                       │
│  REST API /api/v1/*  +  WebSocket /ws/*                          │
└──────────────────────────────┬──────────────────────────────────────┘
                               │
                               v
┌──────────────────────────────────────────────────────────────────────┐
│                    Frontend (Bun + React SPA)                       │
│  /dashboard     - portfolio, recent flips, net worth graph             │
│  /flips         - top flip recommendations with liquidity scores    │
│  /processing    - best processing margins (cannonballs, bars, pots)   │
│  /arbitrage     - GE vs shop arbitrage opportunities                │
│  /news          - OSRS news with price impact predictions          │
│  /trades        - own trade history + PnL                           │
└──────────────────────────────────────────────────────────────────────┘
```

---

## Features

### (a) Arbitrage Detection
- Compare GE sell prices vs NPC shop buy prices (e.g., certain seeds, raw materials)
- Compare GE buy/sell spread across items that can be traded one way profitably
- Alert threshold: >5% margin after GE tax

### (b) Processing Margins
- Maintain a recipe table: inputs → outputs
- Compute profit per unit and profit per hour (using standard alch prices / benchmark hourlies)
- Examples: coal+iron→steel bar, gold→gold bar, cannonball, herb secondary→unf→potion
- Flag items where margin > 0 but volume-limited (daily GE limits)

### (c) Historical Trending + Flip Suggestions
- Store rolling price history (5-min intervals, 90-day retention)
- Compute: 24h trend, 7d trend, volatility (stddev), ROI estimates
- **Liquidity score**: daily trade volume from `prices.runescape.wiki/osrs/`
- Flip score = margin × liquidity_score × confidence
- Filter out flips where max daily volume < 10% of recommended buy qty

### (d) News Impact Analysis
- Sources: Official OSRS RSS, OSRS Wiki news, r/2007scape (Reddit)
- For each new post, use configurable LLM to predict affected items/categories
- Example: "new Slayer boss added" → black d'hide, tassets, verns buffers
- Example: "Mining buff" → ores, bars, smithing items
- Flag historically volatile items when news drops

### (e) Portfolio / Net Worth Tracking
- Track own trades (from RuneLite plugin)
- GP invested, current value (mark-to-market), unrealized PnL
- Realized PnL per item and overall
- Net worth over time (daily snapshots)
- Export to CSV

---

## Data Sources

### Price + Volume Data — PRIMARY: prices.runescape.wiki
- **Latest prices**: `https://prices.runescape.wiki/osrs/`
  - Returns: item_id, buy_price, sell_price, high_price, low_price, avg_price
  - Updates: real-time (5-min scrape recommended)
- **Daily volume**: `https://prices.runescape.wiki/osrs/`
  - The wiki page shows "Volume: X" per item — need to check if this is available via API
  - Fallback: scrape the wiki page directly or use the HTML endpoint
  - Volume = critical for filtering illiquid flips
- **Price history**: `https://prices.runescape.wiki/osrs/1h`, `5m`, `1d` intervals
  - Available at: `https://p prices.runescape.wiki/osrs/5m`, `/1h`, `/6h`

### Price + Volume Data — INVESTIGATE
- OSRS GE official API — does a public one exist?
- `https://api.runescape.com/` — check what endpoints are public
- `https://prices.tyras.dev/` — community mirror, check what data it provides
- OSRS GE Hiscores trade data — any public endpoint?
- Third-party aggregators: OSRS Box, other GE trackers with public APIs

### NPC Shop Prices
- Scraped from OSRS Wiki
- Hardcoded base values for common general store items (seed P2P items that NPCs buy)

### News Sources
- **Official RSS**: `https://secure.runescape.com/m=news/rss`
- **OSRS Wiki news**: `https://oldschool.runescape.wiki/w/RuneScape:News` (scrape)
- **Reddit**: `https://www.reddit.com/r/2007scape/.rss` (RSS for posts)

### Public Trade Volume
- Primary: `prices.runescape.wiki` daily volume column (if accessible via API/scraping)
- Fallback: compute from price stability (stable price = high volume = liquid)

---

## Database Schema (TimescaleDB / PostgreSQL)

```sql
-- Enable TimescaleDB
CREATE EXTENSION IF NOT EXISTS timescaledb CASCADE;

CREATE TABLE items (
    id          BIGINT PRIMARY KEY,
    name        TEXT NOT NULL,
    type        TEXT,
    icon_url    TEXT,
    ge_limit    BIGINT,       -- daily GE limit if applicable
    wiki_url    TEXT,
    is_members  BOOLEAN DEFAULT true
);

CREATE TABLE price_snapshots (
    time        TIMESTAMPTZ NOT NULL,
    item_id     BIGINT NOT NULL REFERENCES items(id),
    buy_price   BIGINT,
    sell_price  BIGINT,
    high_price  BIGINT,
    low_price   BIGINT,
    avg_price   BIGINT,
    volume      BIGINT,         -- daily trade volume from wiki
    PRIMARY KEY (time, item_id)
);

SELECT create_hypertable('price_snapshots', 'time');
CREATE INDEX idx_price_snapshots_item ON price_snapshots(item_id, time DESC);

CREATE TABLE own_trades (
    id              BIGSERIAL PRIMARY KEY,
    item_id         BIGINT NOT NULL REFERENCES items(id),
    side            TEXT NOT NULL,  -- 'BUY' or 'SELL'
    price           BIGINT NOT NULL,
    quantity        BIGINT NOT NULL,
    executed_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    profit          BIGINT,         -- for SELL: realized PnL
    notes           TEXT
);

CREATE TABLE news_posts (
    id          SERIAL PRIMARY KEY,
    source      TEXT NOT NULL,  -- 'official', 'wiki', 'reddit'
    title       TEXT NOT NULL,
    url         TEXT UNIQUE NOT NULL,
    body        TEXT,
    posted_at    TIMESTAMPTZ,
    impact      JSONB,  -- LLM output: {items: [...], confidence: 0.x, reasoning: "..."}
    created_at  TIMESTAMPTZ DEFAULT now()
);

CREATE TABLE processed_items (
    id              SERIAL PRIMARY KEY,
    name            TEXT NOT NULL,
    source          TEXT NOT NULL, -- 'wiki', 'manual'
    inputs          JSONB NOT NULL, -- [{"item_id": 440, "qty": 1}, ...]
    outputs         JSONB NOT NULL, -- [{"item_id": 450, "qty": 1}]
    base_item_id    BIGINT REFERENCES items(id),
    created_at      TIMESTAMPTZ DEFAULT now()
);

CREATE TABLE portfolio_snapshots (
    time        TIMESTAMPTZ NOT NULL DEFAULT now(),
    total_value BIGINT NOT NULL,
    gp_invested BIGINT NOT NULL,
    realized_pnl BIGINT NOT NULL,
    item_values JSONB  -- {item_id: {qty, avg_buy, current_val}}
);

CREATE TABLE arbitrage_opportunities (
    id              SERIAL PRIMARY KEY,
    item_id         BIGINT NOT NULL REFERENCES items(id),
    buy_from        TEXT NOT NULL,  -- 'GE' or 'SHOP'
    sell_to         TEXT NOT NULL,
    buy_price       BIGINT NOT NULL,
    sell_price      BIGINT NOT NULL,
    margin_pct      FLOAT NOT NULL,
    volume_est      BIGINT,
    detected_at     TIMESTAMPTZ DEFAULT now(),
    expires_at      TIMESTAMPTZ
);
```

---

## API Endpoints

```
GET  /api/v1/items                    — list all tracked items
GET  /api/v1/items/:id                — single item with current prices
GET  /api/v1/items/:id/history       — price history (query: ?from=&to=&step=5m|1h|1d)

GET  /api/v1/flips                    — top flip recommendations
     ?min_roi=5&min_liquidity=1000&limit=50
     → [{item, buy_price, sell_price, margin_pct, liquidity_score, score}]

GET  /api/v1/processing               — processing margin opportunities
     → [{recipe, input_cost, output_val, margin, ge_limit, profit_per_hour}]

GET  /api/v1/arbitrage               — current arbitrage opportunities

GET  /api/v1/news                    — news posts with impact analysis
GET  /api/v1/news/:id                — single post with impacted items

GET  /api/v1/portfolio              — current portfolio summary
GET  /api/v1/portfolio/history      — net worth over time
POST /api/v1/trades                 — record own trade (from RuneLite plugin)
GET  /api/v1/trades                 — own trade history
GET  /api/v1/trades/pnl             — realized PnL summary

WS   /ws/prices                     — live price updates
```

---

## LLM Provider Abstraction

All LLM calls go through a pluggable provider interface. Configuration via `config.yaml`.

```yaml
llm:
  provider: "openrouter"          # which provider to use
  model: "anthropic/claude-3.5-sonnet"  # model within that provider
  api_key: "${OPENROUTER_API_KEY}"
  base_url: "https://openrouter.ai/api/v1"  # for proxies like OpenRouter, Ollama

  # Supported providers:
  # - openai:        OpenAI (api.openai.com)
  # - anthropic:     Anthropic (api.anthropic.com)
  # - google:        Google AI (generativelanguage.googleapis.com)
  # - azure:         Azure OpenAI (configurable endpoint)
  # - ollama:        Ollama (local, e.g. http://localhost:11434)
  # - openrouter:    OpenRouter (aggregates many providers/models)
  # - groq:          Groq (fast inference)
```

```go
type LLMProvider interface {
    Generate(ctx context.Context, prompt string) (string, error)
    GenerateJSON(ctx context.Context, prompt string, schema interface{}) (interface{}, error)
}
```

**Provider priority for self-hosted:**
1. **Ollama** (local) — no API key, runs on same machine, privacy-first
2. **OpenRouter** — single API key, access to 100+ models (Claude, GPT, Llama, Mistral, etc.)
3. **Groq** — fast free tier, good for high-volume news analysis

**Model recommendations by provider:**
| Provider | Best model for news analysis | Notes |
|----------|------------------------------|-------|
| Ollama | `llama3.2:3b` or `mistral:7b` | Local, free, privacy-first |
| OpenRouter | `anthropic/claude-3.5-sonnet` | Best quality |
| OpenRouter | `google/gemini-2.0-flash-exp` | Fast + free tier |
| Groq | `llama-3.1-70b-versatile` | Fast, free tier available |

---

## Tech Stack

| Layer | Technology | Notes |
|-------|------------|-------|
| **Backend** | Go | Fast, single binary, great for Docker |
| **Database** | PostgreSQL + TimescaleDB | Time-series price history, Railway managed |
| **Frontend** | Bun + React SPA | Bun = runtime + bundler + package manager |
| **Container** | Docker | Self-hostable, single `docker run` deployment |
| **LLM** | Configurable (OpenAI, Anthropic, Google, Azure, Ollama, OpenRouter, Groq) | Via abstraction layer |
| **Hosting** | Railway (cloud) or self-hosted Docker | Both supported |
| **Plugin** | Java (RuneLite plugin API) | Client-side trade capture |

---

## Deployment Modes

### Mode A: Railway (Cloud)
```bash
# Standard deployment
railway deploy        # builds Docker image, deploys to Railway
```
- Managed Postgres + TimescaleDB via Railway Add-ons
- Environment variables for API keys

### Mode B: Self-Hosted (Docker)
```bash
# Single command deployment
docker run -d \
  --name kucing-osrs \
  -p 8080:8080 \
  -v kucing-osrs-data:/data \
  -e DATABASE_URL="postgres://..." \
  -e OLLAMA_BASE_URL="http://host.docker.internal:11434" \
  kucing-osrs:latest
```
- Supports Ollama for local LLM (no API keys needed)
- SQLite option for zero-dependency local mode
- Docker Compose for full stack: app + postgres + ollama

### Mode C: Development
```bash
go run ./cmd/server
# Frontend: bun dev (in frontend/ dir)
```

---

## RuneLite Plugin (Java)

**What it does:**
1. Listen for GE offer state change events (offer accepted, offer cancelled)
2. When an offer completes: extract item_id, quantity, price, side (buy/sell), timestamp
3. POST to backend `/api/v1/trades`
4. Optional: receive flip alerts via WebSocket and show a notification in-game

**API contract for POST /api/v1/trades:**
```json
{
  "item_id": 2,
  "item_name": "Cannonball",
  "side": "BUY",
  "price": 156,
  "quantity": 10000,
  "executed_at": "2025-04-13T10:30:00Z"
}
```

**Notifications (optional future feature):**
- Plugin subscribes to `/ws/alerts`
- Backend pushes when a watched item hits a target price

---

## Processing Recipes (Initial Set)

| Recipe | Inputs | Output | Notes |
|--------|--------|--------|-------|
| Steel bar | 1× iron ore (440) + 2× coal (453) | 1× steel bar (6703) | Furnace |
| Gold bar | 1× gold ore (445) | 1× gold bar (2357) | Furnace |
| Cannonball | 1× steel bar (6703) | 10× cannonball (2) | Furnace |
| Mithril bar | 1× mithril ore (447) + 4× coal (453) | 1× mithril bar (4539) | Furnace |
| Adamant bar | 1× adamantite ore (449) + 6× coal (453) | 1× adamant bar (4541) | Furnace |
| Super attack (unf) | 1× grimy kwuarm (4698) + 1× secundus (2428) | 1× super attack (2436) | Herblore |
| Super strength (unf) | 1× grimy dwarf weed (4732) + 1× secundus | 1× super strength (4740) | Herblore |

---

## Development Priority

1. **Phase 1** — Core price scraper + REST API + basic flip engine
2. **Phase 2** — Processing margins + arbitrage detection
3. **Phase 3** — Own trade tracking + portfolio
4. **Phase 4** — News scraper + LLM impact analysis (configurable provider)
5. **Phase 5** — RuneLite plugin (Java)
6. **Phase 6** — Frontend dashboard (Bun + React)
7. **Phase 7** — Docker packaging + self-host documentation
