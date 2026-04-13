package api

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"kucing-osrs/internal/db"
)

// Server is the HTTP API server.
type Server struct {
	mux   *chi.Mux
	store db.Store
}

// NewServer creates a new API server.
func NewServer(store db.Store) *Server {
	mux := chi.NewMux()
	mux.Use(middleware.Logger)
	mux.Use(middleware.Recoverer)
	mux.Use(middleware.RequestID)

	s := &Server{mux: mux, store: store}
	s.routes()
	return s
}

// Router returns the http.Handler.
func (s *Server) Router() http.Handler { return s.mux }

func (s *Server) routes() {
	// Health
	mux := s.mux
	mux.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	})

	// API v1
	mux.Route("/api/v1", func(r chi.Router) {
		// Items
		r.Get("/items", s.handleListItems)
		r.Get("/items/{id}", s.handleGetItem)
		r.Get("/items/{id}/history", s.handleGetPriceHistory)

		// Flips
		r.Get("/flips", s.handleGetFlips)

		// Processing
		r.Get("/processing", s.handleGetProcessing)

		// Arbitrage
		r.Get("/arbitrage", s.handleGetArbitrage)

		// News
		r.Get("/news", s.handleListNews)
		r.Get("/news/{id}", s.handleGetNews)

		// Portfolio
		r.Get("/portfolio", s.handleGetPortfolio)
		r.Get("/portfolio/history", s.handleGetPortfolioHistory)

		// Trades
		r.Post("/trades", s.handlePostTrade)
		r.Get("/trades", s.handleListTrades)
		r.Get("/trades/pnl", s.handleGetTradesPnL)
	})
}

// ---------------------------------------------------------------------------
// Items
// ---------------------------------------------------------------------------

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.ListItems(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(items)
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid item id", http.StatusBadRequest)
		return
	}
	item, err := s.store.GetItem(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if item == nil {
		http.Error(w, "item not found", http.StatusNotFound)
		return
	}
	json.NewEncoder(w).Encode(item)
}

func (s *Server) handleGetPriceHistory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid item id", http.StatusBadRequest)
		return
	}

	fromStr := r.URL.Query().Get("from")
	toStr := r.URL.Query().Get("to")
	step := r.URL.Query().Get("step")

	var from, to time.Time
	var t time.Time
	if fromStr != "" {
		t, err = time.Parse(time.RFC3339, fromStr)
		if err != nil {
			http.Error(w, "invalid from date", http.StatusBadRequest)
			return
		}
		from = t
	} else {
		from = time.Now().Add(-7 * 24 * time.Hour)
	}
	if toStr != "" {
		t, err = time.Parse(time.RFC3339, toStr)
		if err != nil {
			http.Error(w, "invalid to date", http.StatusBadRequest)
			return
		}
		to = t
	} else {
		to = time.Now()
	}
	if step == "" {
		step = "5m"
	}

	prices, err := s.store.GetPriceHistory(r.Context(), id, from, to, step)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(prices)
}

// ---------------------------------------------------------------------------
// Flips
// ---------------------------------------------------------------------------

type Flip struct {
	ItemID       int64  `json:"item_id"`
	ItemName     string `json:"item_name"`
	BuyPrice     int64  `json:"buy_price"`
	SellPrice    int64  `json:"sell_price"`
	Margin      int64  `json:"margin"`
	MarginPct   float64 `json:"margin_pct"`
	Volume      int64  `json:"volume"`
	LiquidityScore float64 `json:"liquidity_score"`
	Score       float64 `json:"score"`
}

func (s *Server) handleGetFlips(w http.ResponseWriter, r *http.Request) {
	minROI, _ := strconv.ParseFloat(r.URL.Query().Get("min_roi"), 64)
	minLiquidity, _ := strconv.ParseInt(r.URL.Query().Get("min_liquidity"), 10, 64)
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		limit = 50
	}

	prices, err := s.store.GetLatestPrices(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	items, err := s.store.ListItems(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	itemMap := make(map[int64]*db.Item)
	for _, it := range items {
		itemMap[it.ID] = it
	}

	var flips []Flip
	for _, p := range prices {
		if p.BuyPrice == 0 || p.SellPrice == 0 {
			continue
		}
		margin := p.SellPrice - p.BuyPrice
		if margin <= 0 {
			continue
		}
		marginPct := float64(margin) / float64(p.BuyPrice) * 100
		if minROI > 0 && marginPct < minROI {
			continue
		}
		// Liquidity score: higher volume = more liquid = better
		// Volume 0 means we can't assess liquidity
		liquidityScore := float64(p.Volume) / 1000000 // normalize
		if minLiquidity > 0 && p.Volume < minLiquidity {
			continue
		}
		score := marginPct * liquidityScore
		if score <= 0 {
			score = marginPct // fallback if no volume data
		}
		itemName := ""
		if it, ok := itemMap[p.ItemID]; ok {
			itemName = it.Name
		}
		flips = append(flips, Flip{
			ItemID:         p.ItemID,
			ItemName:       itemName,
			BuyPrice:       p.BuyPrice,
			SellPrice:     p.SellPrice,
			Margin:        margin,
			MarginPct:     marginPct,
			Volume:        p.Volume,
			LiquidityScore: liquidityScore,
			Score:         score,
		})
	}

	// Sort by score descending
	for i := 0; i < len(flips); i++ {
		for j := i + 1; j < len(flips); j++ {
			if flips[j].Score > flips[i].Score {
				flips[i], flips[j] = flips[j], flips[i]
			}
		}
	}
	if len(flips) > limit {
		flips = flips[:limit]
	}
	json.NewEncoder(w).Encode(flips)
}

// ---------------------------------------------------------------------------
// Processing
// ---------------------------------------------------------------------------

type ProcessingOpportunity struct {
	Recipe        string `json:"recipe"`
	InputCost     int64  `json:"input_cost"`
	OutputValue   int64  `json:"output_value"`
	Margin        int64  `json:"margin"`
	MarginPct     float64 `json:"margin_pct"`
	GELimit       int64  `json:"ge_limit,omitempty"`
	ProfitPerHour int64  `json:"profit_per_hour_estimate"`
}

func (s *Server) handleGetProcessing(w http.ResponseWriter, r *http.Request) {
	recipes, err := s.store.ListRecipes(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	prices, err := s.store.GetLatestPrices(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	priceMap := make(map[int64]int64)
	for _, p := range prices {
		priceMap[p.ItemID] = p.BuyPrice
	}

	var opportunities []ProcessingOpportunity
	for _, recipe := range recipes {
		inputCost := computeInputCost(recipe.Inputs, priceMap)
		outputValue := computeOutputValue(recipe.Outputs, priceMap)
		margin := outputValue - inputCost
		if margin <= 0 {
			continue
		}
		marginPct := float64(margin) / float64(inputCost) * 100
		// Estimate: assume 60 items/hour for standard processing
		profitPerHour := margin * 60
		opportunities = append(opportunities, ProcessingOpportunity{
			Recipe:        recipe.Name,
			InputCost:     inputCost,
			OutputValue:   outputValue,
			Margin:        margin,
			MarginPct:     marginPct,
			GELimit:       0,
			ProfitPerHour: profitPerHour,
		})
	}

	// Sort by margin descending
	for i := 0; i < len(opportunities); i++ {
		for j := i + 1; j < len(opportunities); j++ {
			if opportunities[j].Margin > opportunities[i].Margin {
				opportunities[i], opportunities[j] = opportunities[j], opportunities[i]
			}
		}
	}
	json.NewEncoder(w).Encode(opportunities)
}

func computeInputCost(inputs db.JSONB, priceMap map[int64]int64) int64 {
	var total int64
	for itemID, qty := range inputs {
		id, _ := itemIDToInt64(itemID)
		q, _ := interfaceToInt64(qty)
		if price, ok := priceMap[id]; ok {
			total += price * q
		}
	}
	return total
}

func computeOutputValue(outputs db.JSONB, priceMap map[int64]int64) int64 {
	var total int64
	for itemID, qty := range outputs {
		id, _ := itemIDToInt64(itemID)
		q, _ := interfaceToInt64(qty)
		if price, ok := priceMap[id]; ok {
			total += price * q
		}
	}
	return total
}

func itemIDToInt64(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case string:
		i, err := strconv.ParseInt(n, 10, 64)
		return i, err == nil
	}
	return 0, false
}

func interfaceToInt64(v interface{}) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), true
	case int64:
		return n, true
	case int:
		return int64(n), true
	case string:
		i, err := strconv.ParseInt(n, 10, 64)
		return i, err == nil
	}
	return 0, false
}

// ---------------------------------------------------------------------------
// Arbitrage
// ---------------------------------------------------------------------------

func (s *Server) handleGetArbitrage(w http.ResponseWriter, r *http.Request) {
	minMargin, _ := strconv.ParseFloat(r.URL.Query().Get("min_margin"), 64)
	if minMargin == 0 {
		minMargin = 5.0
	}
	opps, err := s.store.ListArbitrageOpportunities(r.Context(), minMargin)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(opps)
}

// ---------------------------------------------------------------------------
// News
// ---------------------------------------------------------------------------

func (s *Server) handleListNews(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		limit = 20
	}
	posts, err := s.store.ListNewsPosts(r.Context(), limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(posts)
}

func (s *Server) handleGetNews(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		http.Error(w, "invalid id", http.StatusBadRequest)
		return
	}
	post, err := s.store.GetNewsPost(r.Context(), id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if post == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	json.NewEncoder(w).Encode(post)
}

// ---------------------------------------------------------------------------
// Portfolio
// ---------------------------------------------------------------------------

type Portfolio struct {
	TotalValue  int64 `json:"total_value"`
	GPInvested  int64 `json:"gp_invested"`
	RealizedPnL int64 `json:"realized_pnl"`
}

func (s *Server) handleGetPortfolio(w http.ResponseWriter, r *http.Request) {
	// Get current holdings from the most recent portfolio snapshot
	// Or compute from open trades
	// For now, return a placeholder
	json.NewEncoder(w).Encode(Portfolio{
		TotalValue:  0,
		GPInvested:  0,
		RealizedPnL: 0,
	})
}

func (s *Server) handleGetPortfolioHistory(w http.ResponseWriter, r *http.Request) {
	from := time.Now().Add(-30 * 24 * time.Hour)
	to := time.Now()
	snaps, err := s.store.GetPortfolioHistory(r.Context(), from, to)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(snaps)
}

// ---------------------------------------------------------------------------
// Trades
// ---------------------------------------------------------------------------

func (s *Server) handlePostTrade(w http.ResponseWriter, r *http.Request) {
	var trade db.Trade
	if err := json.NewDecoder(r.Body).Decode(&trade); err != nil {
		http.Error(w, "invalid JSON: "+err.Error(), http.StatusBadRequest)
		return
	}
	if trade.Side != "BUY" && trade.Side != "SELL" {
		http.Error(w, "side must be BUY or SELL", http.StatusBadRequest)
		return
	}
	if trade.ExecutedAt.IsZero() {
		trade.ExecutedAt = time.Now()
	}
	if err := s.store.InsertTrade(r.Context(), &trade); err != nil {
		log.Printf("insert trade error: %v", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(trade)
}

func (s *Server) handleListTrades(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		limit = 100
	}
	trades, err := s.store.ListTrades(r.Context(), limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	json.NewEncoder(w).Encode(trades)
}

type PnLSummary struct {
	TotalRealizedPnL int64            `json:"total_realized_pnl"`
	ByItem          map[int64]int64  `json:"by_item"`
}

func (s *Server) handleGetTradesPnL(w http.ResponseWriter, r *http.Request) {
	// Compute realized PnL from all SELL trades that have a profit field
	ctx := r.Context()
	trades, err := s.store.ListTrades(ctx, 10000)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var totalPnL int64
	byItem := make(map[int64]int64)
	for _, t := range trades {
		if t.Side == "SELL" && t.Profit != nil {
			totalPnL += *t.Profit
			byItem[t.ItemID] += *t.Profit
		}
	}
	json.NewEncoder(w).Encode(PnLSummary{
		TotalRealizedPnL: totalPnL,
		ByItem:          byItem,
	})
}
