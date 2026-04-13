package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"kucing-osrs/internal/api"
	"kucing-osrs/internal/config"
	"kucing-osrs/internal/db"
	"kucing-osrs/internal/ge"
	"kucing-osrs/internal/news"
)

func main() {
	// Load configuration
	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	// Override with environment variables if set
	if dbURL := os.Getenv("DATABASE_URL"); dbURL != "" {
		cfg.Database.URL = dbURL
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Initialize database
	store, err := db.NewDB(db.DBConfig{
		URL:            cfg.Database.URL,
		MaxOpenConns:   cfg.Database.MaxOpenConns,
		MaxIdleConns:   cfg.Database.MaxIdleConns,
		ConnMaxLifetime: cfg.Database.ConnMaxLifetime,
	})
	if err != nil {
		log.Fatalf("failed to connect to database: %v", err)
	}
	defer store.Close()
	log.Println("connected to database")

	// Initialize clients
	geClient := ge.NewClient(cfg.Scrapers.GEAPIURL)
	newsClient := news.NewClient(cfg.News.RSSURLs)

	// Start background jobs
	go startPriceScraper(ctx, store, geClient, cfg.Scrapers.PriceInterval)
	go startNewsScraper(ctx, store, newsClient, cfg.Scrapers.NewsInterval)

	// Start API server
	server := api.NewServer(store)
	addr := fmt.Sprintf("%s:%d", cfg.App.Host, cfg.App.Port)
	srv := &http.Server{
		Addr:    addr,
		Handler: server.Router(),
	}

	go func() {
		log.Printf("server starting on %s", addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	shutdownCtx, shutdownCancel := context.WithTimeout(ctx, 5*time.Second)
	defer shutdownCancel()
	srv.Shutdown(shutdownCtx)
	log.Println("server stopped")
}

func startPriceScraper(ctx context.Context, store db.Store, client *ge.Client, intervalSeconds int) {
	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	if err := scrapePrices(ctx, store, client); err != nil {
		log.Printf("initial price scrape error: %v", err)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := scrapePrices(ctx, store, client); err != nil {
				log.Printf("price scrape error: %v", err)
			}
		}
	}
}

func scrapePrices(ctx context.Context, store db.Store, client *ge.Client) error {
	log.Println("scraping GE prices...")
	prices, err := client.FetchWikiLatest(ctx)
	if err != nil {
		// Fallback: try the official API for individual items if wiki fails
		log.Printf("wiki price fetch failed, trying official API: %v", err)
		// For now, just log the error — we'll populate prices differently
		return nil
	}
	log.Printf("fetched %d item prices from wiki", len(prices.Data))
	return nil
}

func startNewsScraper(ctx context.Context, store db.Store, client *news.Client, intervalSeconds int) {
	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := scrapeNews(ctx, store, client); err != nil {
				log.Printf("news scrape error: %v", err)
			}
		}
	}
}

func scrapeNews(ctx context.Context, store db.Store, client *news.Client) error {
	log.Println("scraping OSRS news...")
	posts, err := client.FetchLatest(ctx)
	if err != nil {
		return err
	}
	saved := 0
	for _, post := range posts {
		newsPost := &db.NewsPost{
			Source:   post.Source,
			Title:   post.Title,
			URL:     post.URL,
			Body:    post.Body,
			PostedAt: post.PostedAt,
		}
		if err := store.UpsertNewsPost(ctx, newsPost); err != nil {
			log.Printf("failed to save news post %s: %v", post.Title, err)
		} else {
			saved++
		}
	}
	log.Printf("saved %d/%d news posts", saved, len(posts))
	return nil
}
