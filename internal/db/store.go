package db

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	_ "github.com/lib/pq"
)

// Store is the database store interface.
type Store interface {
	// Items
	UpsertItem(ctx context.Context, item *Item) error
	GetItem(ctx context.Context, id int64) (*Item, error)
	ListItems(ctx context.Context) ([]*Item, error)

	// Price snapshots
	UpsertPrices(ctx context.Context, prices []*PriceSnapshot) error
	GetPriceHistory(ctx context.Context, itemID int64, from, to time.Time, step string) ([]*PriceSnapshot, error)
	GetLatestPrices(ctx context.Context) ([]*PriceSnapshot, error)

	// Own trades
	InsertTrade(ctx context.Context, trade *Trade) error
	ListTrades(ctx context.Context, limit int) ([]*Trade, error)
	GetTradesByItem(ctx context.Context, itemID int64) ([]*Trade, error)

	// News
	UpsertNewsPost(ctx context.Context, post *NewsPost) error
	ListNewsPosts(ctx context.Context, limit int) ([]*NewsPost, error)
	GetNewsPost(ctx context.Context, id int64) (*NewsPost, error)

	// Portfolio snapshots
	InsertPortfolioSnapshot(ctx context.Context, snap *PortfolioSnapshot) error
	GetPortfolioHistory(ctx context.Context, from, to time.Time) ([]*PortfolioSnapshot, error)

	// Arbitrage
	InsertArbitrageOpportunity(ctx context.Context, opp *ArbitrageOpportunity) error
	ListArbitrageOpportunities(ctx context.Context, minMargin float64) ([]*ArbitrageOpportunity, error)

	// Processing recipes
	UpsertRecipe(ctx context.Context, recipe *Recipe) error
	ListRecipes(ctx context.Context) ([]*Recipe, error)

	// Close closes the database connection.
	Close() error
}

// DB is the main database implementation.
type DB struct {
	db *sql.DB
}

// New creates a new database connection.
func New(url string) (*DB, error) {
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping db: %w", err)
	}
	return &DB{db: db}, nil
}

// NewDB creates a new Store from a config.
func NewDB(cfg DBConfig) (Store, error) {
	return New(cfg.URL)
}

// DBConfig holds database connection settings.
type DBConfig struct {
	URL            string
	MaxOpenConns   int
	MaxIdleConns   int
	ConnMaxLifetime int // seconds
}

// Open opens a database connection with the given config.
func (c *DBConfig) Open() (*DB, error) {
	db, err := sql.Open("postgres", c.URL)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(c.MaxOpenConns)
	db.SetMaxIdleConns(c.MaxIdleConns)
	if c.ConnMaxLifetime > 0 {
		db.SetConnMaxLifetime(time.Duration(c.ConnMaxLifetime) * time.Second)
	}
	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}
	return &DB{db: db}, nil
}

func (d *DB) Close() error { return d.db.Close() }

// ---------------------------------------------------------------------------
// Model types
// ---------------------------------------------------------------------------

type Item struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type,omitempty"`
	IconURL   string `json:"icon_url,omitempty"`
	GELimit   int64  `json:"ge_limit,omitempty"`
	WikiURL   string `json:"wiki_url,omitempty"`
	IsMembers bool   `json:"is_members"`
}

type PriceSnapshot struct {
	Time      time.Time `json:"time"`
	ItemID    int64     `json:"item_id"`
	BuyPrice  int64     `json:"buy_price"`
	SellPrice int64     `json:"sell_price"`
	HighPrice int64     `json:"high_price"`
	LowPrice  int64     `json:"low_price"`
	AvgPrice  int64     `json:"avg_price"`
	Volume    int64     `json:"volume"`
}

type Trade struct {
	ID          int64     `json:"id"`
	ItemID      int64     `json:"item_id"`
	ItemName    string    `json:"item_name,omitempty"`
	Side        string    `json:"side"` // "BUY" or "SELL"
	Price       int64     `json:"price"`
	Quantity    int64     `json:"quantity"`
	ExecutedAt  time.Time `json:"executed_at"`
	Profit      *int64    `json:"profit,omitempty"`
	Notes       string    `json:"notes,omitempty"`
}

type NewsPost struct {
	ID        int64     `json:"id"`
	Source    string    `json:"source"` // "official", "wiki", "reddit"
	Title     string    `json:"title"`
	URL       string    `json:"url"`
	Body      string    `json:"body,omitempty"`
	PostedAt  time.Time `json:"posted_at,omitempty"`
	Impact    *JSONB    `json:"impact,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type JSONB map[string]interface{}

type PortfolioSnapshot struct {
	Time        time.Time `json:"time"`
	TotalValue  int64     `json:"total_value"`
	GPInvested  int64     `json:"gp_invested"`
	RealizedPnL int64     `json:"realized_pnl"`
	ItemValues  JSONB     `json:"item_values,omitempty"`
}

type ArbitrageOpportunity struct {
	ID         int64     `json:"id"`
	ItemID     int64     `json:"item_id"`
	ItemName   string    `json:"item_name,omitempty"`
	BuyFrom    string    `json:"buy_from"`  // "GE" or "SHOP"
	SellTo     string    `json:"sell_to"`   // "GE" or "SHOP"
	BuyPrice   int64     `json:"buy_price"`
	SellPrice  int64     `json:"sell_price"`
	MarginPct  float64   `json:"margin_pct"`
	VolumeEst  int64     `json:"volume_est"`
	DetectedAt time.Time `json:"detected_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
}

type Recipe struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Source     string `json:"source"` // "wiki", "manual"
	Inputs     JSONB  `json:"inputs"`  // [{"item_id": 440, "qty": 1}, ...]
	Outputs    JSONB  `json:"outputs"` // [{"item_id": 450, "qty": 1}]
	BaseItemID *int64 `json:"base_item_id,omitempty"`
}
