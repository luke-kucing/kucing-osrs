package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Items
// ---------------------------------------------------------------------------

func (d *DB) UpsertItem(ctx context.Context, item *Item) error {
	query := `
	INSERT INTO items (id, name, type, icon_url, ge_limit, wiki_url, is_members)
	VALUES ($1, $2, $3, $4, $5, $6, $7)
	ON CONFLICT (id) DO UPDATE SET
		name = EXCLUDED.name,
		type = EXCLUDED.type,
		icon_url = EXCLUDED.icon_url,
		ge_limit = EXCLUDED.ge_limit,
		wiki_url = EXCLUDED.wiki_url,
		is_members = EXCLUDED.is_members
	`
	_, err := d.db.ExecContext(ctx, query, item.ID, item.Name, item.Type, item.IconURL, item.GELimit, item.WikiURL, item.IsMembers)
	return err
}

func (d *DB) GetItem(ctx context.Context, id int64) (*Item, error) {
	query := `SELECT id, name, type, icon_url, ge_limit, wiki_url, is_members FROM items WHERE id = $1`
	row := d.db.QueryRowContext(ctx, query, id)
	var item Item
	var iconURL, wikiURL sql.NullString
	var itemType sql.NullString
	var geLimit sql.NullInt64
	err := row.Scan(&item.ID, &item.Name, &itemType, &iconURL, &geLimit, &wikiURL, &item.IsMembers)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item.IconURL = iconURL.String
	item.WikiURL = wikiURL.String
	item.Type = itemType.String
	item.GELimit = geLimit.Int64
	return &item, nil
}

func (d *DB) ListItems(ctx context.Context) ([]*Item, error) {
	query := `SELECT id, name, type, icon_url, ge_limit, wiki_url, is_members FROM items ORDER BY name`
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []*Item
	for rows.Next() {
		var item Item
		var iconURL, wikiURL sql.NullString
		var itemType sql.NullString
		var geLimit sql.NullInt64
		if err := rows.Scan(&item.ID, &item.Name, &itemType, &iconURL, &geLimit, &wikiURL, &item.IsMembers); err != nil {
			return nil, err
		}
		item.IconURL = iconURL.String
		item.WikiURL = wikiURL.String
		item.Type = itemType.String
		item.GELimit = geLimit.Int64
		items = append(items, &item)
	}
	return items, rows.Err()
}

// ---------------------------------------------------------------------------
// Price snapshots
// ---------------------------------------------------------------------------

func (d *DB) UpsertPrices(ctx context.Context, prices []*PriceSnapshot) error {
	tx, err := d.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO price_snapshots (time, item_id, buy_price, sell_price, high_price, low_price, avg_price, volume)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (time, item_id) DO UPDATE SET
			buy_price = EXCLUDED.buy_price,
			sell_price = EXCLUDED.sell_price,
			high_price = EXCLUDED.high_price,
			low_price = EXCLUDED.low_price,
			avg_price = EXCLUDED.avg_price,
			volume = EXCLUDED.volume
	`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, p := range prices {
		_, err := stmt.ExecContext(ctx, p.Time, p.ItemID, p.BuyPrice, p.SellPrice, p.HighPrice, p.LowPrice, p.AvgPrice, p.Volume)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *DB) GetPriceHistory(ctx context.Context, itemID int64, from, to time.Time, step string) ([]*PriceSnapshot, error) {
	// Determine the bucket size based on step
	bucketSQL := "time_bucket('5 minutes', time)"
	switch step {
	case "1h":
		bucketSQL = "time_bucket('1 hour', time)"
	case "1d":
		bucketSQL = "time_bucket('1 day', time)"
	}

	query := fmt.Sprintf(`
		SELECT %s as bucket,
			   item_id,
			   AVG(buy_price) as buy_price,
			   AVG(sell_price) as sell_price,
			   MAX(high_price) as high_price,
			   MIN(low_price) as low_price,
			   AVG(avg_price) as avg_price,
			   SUM(volume) as volume
		FROM price_snapshots
		WHERE item_id = $1 AND time >= $2 AND time <= $3
		GROUP BY bucket, item_id
		ORDER BY bucket
	`, bucketSQL)

	rows, err := d.db.QueryContext(ctx, query, itemID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var prices []*PriceSnapshot
	for rows.Next() {
		var p PriceSnapshot
		if err := rows.Scan(&p.Time, &p.ItemID, &p.BuyPrice, &p.SellPrice, &p.HighPrice, &p.LowPrice, &p.AvgPrice, &p.Volume); err != nil {
			return nil, err
		}
		prices = append(prices, &p)
	}
	return prices, rows.Err()
}

func (d *DB) GetLatestPrices(ctx context.Context) ([]*PriceSnapshot, error) {
	query := `
		WITH latest AS (
			SELECT DISTINCT ON (item_id)
				item_id, time, buy_price, sell_price, high_price, low_price, avg_price, volume
			FROM price_snapshots
			ORDER BY item_id, time DESC
		)
		SELECT item_id, time, buy_price, sell_price, high_price, low_price, avg_price, volume
		FROM latest
		ORDER BY item_id
	`
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var prices []*PriceSnapshot
	for rows.Next() {
		var p PriceSnapshot
		if err := rows.Scan(&p.ItemID, &p.Time, &p.BuyPrice, &p.SellPrice, &p.HighPrice, &p.LowPrice, &p.AvgPrice, &p.Volume); err != nil {
			return nil, err
		}
		prices = append(prices, &p)
	}
	return prices, rows.Err()
}

// ---------------------------------------------------------------------------
// Trades
// ---------------------------------------------------------------------------

func (d *DB) InsertTrade(ctx context.Context, trade *Trade) error {
	query := `
		INSERT INTO own_trades (item_id, side, price, quantity, executed_at, profit, notes)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id
	`
	return d.db.QueryRowContext(ctx, query,
		trade.ItemID, trade.Side, trade.Price, trade.Quantity, trade.ExecutedAt, trade.Profit, trade.Notes,
	).Scan(&trade.ID)
}

func (d *DB) ListTrades(ctx context.Context, limit int) ([]*Trade, error) {
	query := `
		SELECT t.id, t.item_id, COALESCE(i.name, ''), t.side, t.price, t.quantity, t.executed_at, t.profit, t.notes
		FROM own_trades t
		LEFT JOIN items i ON i.id = t.item_id
		ORDER BY t.executed_at DESC
		LIMIT $1
	`
	rows, err := d.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var trades []*Trade
	for rows.Next() {
		var t Trade
		var notes sql.NullString
		var profit sql.NullInt64
		if err := rows.Scan(&t.ID, &t.ItemID, &t.ItemName, &t.Side, &t.Price, &t.Quantity, &t.ExecutedAt, &profit, &notes); err != nil {
			return nil, err
		}
		t.Notes = notes.String
		if profit.Valid {
			t.Profit = &profit.Int64
		}
		trades = append(trades, &t)
	}
	return trades, rows.Err()
}

func (d *DB) GetTradesByItem(ctx context.Context, itemID int64) ([]*Trade, error) {
	query := `
		SELECT id, item_id, side, price, quantity, executed_at, profit, notes
		FROM own_trades
		WHERE item_id = $1
		ORDER BY executed_at DESC
	`
	rows, err := d.db.QueryContext(ctx, query, itemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var trades []*Trade
	for rows.Next() {
		var t Trade
		var notes sql.NullString
		var profit sql.NullInt64
		if err := rows.Scan(&t.ID, &t.ItemID, &t.Side, &t.Price, &t.Quantity, &t.ExecutedAt, &profit, &notes); err != nil {
			return nil, err
		}
		t.Notes = notes.String
		if profit.Valid {
			t.Profit = &profit.Int64
		}
		trades = append(trades, &t)
	}
	return trades, rows.Err()
}

// ---------------------------------------------------------------------------
// News
// ---------------------------------------------------------------------------

func (d *DB) UpsertNewsPost(ctx context.Context, post *NewsPost) error {
	query := `
		INSERT INTO news_posts (source, title, url, body, posted_at, impact, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (url) DO UPDATE SET
			title = EXCLUDED.title,
			body = EXCLUDED.body,
			posted_at = EXCLUDED.posted_at,
			impact = EXCLUDED.impact
		RETURNING id
	`
	var impactBytes []byte
	var err error
	if post.Impact != nil {
		impactBytes, err = json.Marshal(post.Impact)
		if err != nil {
			return err
		}
	}
	return d.db.QueryRowContext(ctx, query,
		post.Source, post.Title, post.URL, post.Body, post.PostedAt, impactBytes, post.CreatedAt,
	).Scan(&post.ID)
}

func (d *DB) ListNewsPosts(ctx context.Context, limit int) ([]*NewsPost, error) {
	query := `
		SELECT id, source, title, url, body, posted_at, impact, created_at
		FROM news_posts
		ORDER BY posted_at DESC
		LIMIT $1
	`
	rows, err := d.db.QueryContext(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanNewsPosts(rows)
}

func (d *DB) GetNewsPost(ctx context.Context, id int64) (*NewsPost, error) {
	query := `
		SELECT id, source, title, url, body, posted_at, impact, created_at
		FROM news_posts
		WHERE id = $1
	`
	row := d.db.QueryRowContext(ctx, query, id)
	rows, err := rowToNewsPost(row)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return rows[0], nil
}

func scanNewsPosts(rows *sql.Rows) ([]*NewsPost, error) {
	var posts []*NewsPost
	for rows.Next() {
		var p NewsPost
		var body sql.NullString
		var postedAt sql.NullTime
		var impactBytes []byte
		var source, title, url string
		var createdAt sql.NullTime

		if err := rows.Scan(&p.ID, &source, &title, &url, &body, &postedAt, &impactBytes, &createdAt); err != nil {
			return nil, err
		}
		p.Source = source
		p.Title = title
		p.URL = url
		p.Body = body.String
		if postedAt.Valid {
			p.PostedAt = postedAt.Time
		}
		if createdAt.Valid {
			p.CreatedAt = createdAt.Time
		}
		if impactBytes != nil {
			var impact JSONB
			if err := json.Unmarshal(impactBytes, &impact); err == nil {
				p.Impact = &impact
			}
		}
		posts = append(posts, &p)
	}
	return posts, rows.Err()
}

func rowToNewsPost(row *sql.Row) ([]*NewsPost, error) {
	var p NewsPost
	var body sql.NullString
	var postedAt sql.NullTime
	var impactBytes []byte
	var source, title, url string
	var createdAt sql.NullTime

	err := row.Scan(&p.ID, &source, &title, &url, &body, &postedAt, &impactBytes, &createdAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.Source = source
	p.Title = title
	p.URL = url
	p.Body = body.String
	if postedAt.Valid {
		p.PostedAt = postedAt.Time
	}
	if createdAt.Valid {
		p.CreatedAt = createdAt.Time
	}
	if impactBytes != nil {
		var impact JSONB
		if err := json.Unmarshal(impactBytes, &impact); err == nil {
			p.Impact = &impact
		}
	}
	return []*NewsPost{&p}, nil
}

// ---------------------------------------------------------------------------
// Portfolio snapshots
// ---------------------------------------------------------------------------

func (d *DB) InsertPortfolioSnapshot(ctx context.Context, snap *PortfolioSnapshot) error {
	itemValuesBytes, err := json.Marshal(snap.ItemValues)
	if err != nil {
		return err
	}
	query := `
		INSERT INTO portfolio_snapshots (time, total_value, gp_invested, realized_pnl, item_values)
		VALUES ($1, $2, $3, $4, $5)
	`
	_, err = d.db.ExecContext(ctx, query, snap.Time, snap.TotalValue, snap.GPInvested, snap.RealizedPnL, itemValuesBytes)
	return err
}

func (d *DB) GetPortfolioHistory(ctx context.Context, from, to time.Time) ([]*PortfolioSnapshot, error) {
	query := `
		SELECT time, total_value, gp_invested, realized_pnl, item_values
		FROM portfolio_snapshots
		WHERE time >= $1 AND time <= $2
		ORDER BY time
	`
	rows, err := d.db.QueryContext(ctx, query, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var snaps []*PortfolioSnapshot
	for rows.Next() {
		var s PortfolioSnapshot
		var itemValuesBytes []byte
		if err := rows.Scan(&s.Time, &s.TotalValue, &s.GPInvested, &s.RealizedPnL, &itemValuesBytes); err != nil {
			return nil, err
		}
		if itemValuesBytes != nil {
			var iv JSONB
			if err := json.Unmarshal(itemValuesBytes, &iv); err == nil {
				s.ItemValues = iv
			}
		}
		snaps = append(snaps, &s)
	}
	return snaps, rows.Err()
}

// ---------------------------------------------------------------------------
// Arbitrage
// ---------------------------------------------------------------------------

func (d *DB) InsertArbitrageOpportunity(ctx context.Context, opp *ArbitrageOpportunity) error {
	query := `
		INSERT INTO arbitrage_opportunities (item_id, buy_from, sell_to, buy_price, sell_price, margin_pct, volume_est, detected_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id
	`
	return d.db.QueryRowContext(ctx, query,
		opp.ItemID, opp.BuyFrom, opp.SellTo, opp.BuyPrice, opp.SellPrice,
		opp.MarginPct, opp.VolumeEst, opp.DetectedAt, opp.ExpiresAt,
	).Scan(&opp.ID)
}

func (d *DB) ListArbitrageOpportunities(ctx context.Context, minMargin float64) ([]*ArbitrageOpportunity, error) {
	query := `
		SELECT a.id, a.item_id, COALESCE(i.name, ''), a.buy_from, a.sell_to,
			   a.buy_price, a.sell_price, a.margin_pct, a.volume_est, a.detected_at, a.expires_at
		FROM arbitrage_opportunities a
		LEFT JOIN items i ON i.id = a.item_id
		WHERE a.margin_pct >= $1
		  AND (a.expires_at IS NULL OR a.expires_at > NOW())
		ORDER BY a.margin_pct DESC
		LIMIT 100
	`
	rows, err := d.db.QueryContext(ctx, query, minMargin)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var opps []*ArbitrageOpportunity
	for rows.Next() {
		var o ArbitrageOpportunity
		var expiresAt sql.NullTime
		if err := rows.Scan(&o.ID, &o.ItemID, &o.ItemName, &o.BuyFrom, &o.SellTo,
			&o.BuyPrice, &o.SellPrice, &o.MarginPct, &o.VolumeEst, &o.DetectedAt, &expiresAt); err != nil {
			return nil, err
		}
		if expiresAt.Valid {
			o.ExpiresAt = &expiresAt.Time
		}
		opps = append(opps, &o)
	}
	return opps, rows.Err()
}

// ---------------------------------------------------------------------------
// Processing recipes
// ---------------------------------------------------------------------------

func (d *DB) UpsertRecipe(ctx context.Context, recipe *Recipe) error {
	inputsBytes, err := json.Marshal(recipe.Inputs)
	if err != nil {
		return err
	}
	outputsBytes, err := json.Marshal(recipe.Outputs)
	if err != nil {
		return err
	}
	query := `
		INSERT INTO recipes (name, source, inputs, outputs, base_item_id)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (name) DO UPDATE SET
			source = EXCLUDED.source,
			inputs = EXCLUDED.inputs,
			outputs = EXCLUDED.outputs,
			base_item_id = EXCLUDED.base_item_id
		RETURNING id
	`
	return d.db.QueryRowContext(ctx, query,
		recipe.Name, recipe.Source, inputsBytes, outputsBytes, recipe.BaseItemID,
	).Scan(&recipe.ID)
}

func (d *DB) ListRecipes(ctx context.Context) ([]*Recipe, error) {
	query := `SELECT id, name, source, inputs, outputs, base_item_id FROM recipes ORDER BY name`
	rows, err := d.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var recipes []*Recipe
	for rows.Next() {
		var r Recipe
		var inputsBytes, outputsBytes []byte
		var baseItemID sql.NullInt64
		if err := rows.Scan(&r.ID, &r.Name, &r.Source, &inputsBytes, &outputsBytes, &baseItemID); err != nil {
			return nil, err
		}
		json.Unmarshal(inputsBytes, &r.Inputs)
		json.Unmarshal(outputsBytes, &r.Outputs)
		if baseItemID.Valid {
			r.BaseItemID = &baseItemID.Int64
		}
		recipes = append(recipes, &r)
	}
	return recipes, rows.Err()
}

// ---------------------------------------------------------------------------
// Utility
// ---------------------------------------------------------------------------

// rawExec is for internal use (migrations).
func (d *DB) rawExec(ctx context.Context, query string, args ...interface{}) error {
	_, err := d.db.ExecContext(ctx, query, args...)
	return err
}

// DB returns the underlying sql.DB for advanced use.
func (d *DB) DB() *sql.DB { return d.db }

// In returns a slice of placeholders for IN clauses.
func In(n int) string {
	return "$" + strings.Join(func() []string {
		var parts []string
		for i := 1; i <= n; i++ {
			parts = append(parts, fmt.Sprintf("%d", i))
		}
		return parts
	}(), ", $")
}
