package config

import (
	"fmt"
	"os"
	"strings"
)

type Config struct {
	AppPassword        string
	DataDir            string
	HTTPAddr           string
	CookieSecure       bool
	IGDBClientID       string
	IGDBClientSecret   string
	PriceChartingToken string
	EbayClientID       string
	EbayClientSecret   string
	EbayMarketplace    string
	TheGamesDBAPIKey   string
	LaunchBoxEnabled   bool
	MusicBrainzContact string
	TMDBAPIKey         string
}

func FromEnv() (Config, error) {
	cfg := Config{
		AppPassword:        strings.TrimSpace(os.Getenv("APP_PASSWORD")),
		DataDir:            getenv("DATA_DIR", "./data"),
		HTTPAddr:           getenv("HTTP_ADDR", ":8080"),
		CookieSecure:       truthy(os.Getenv("COOKIE_SECURE")),
		IGDBClientID:       os.Getenv("IGDB_CLIENT_ID"),
		IGDBClientSecret:   os.Getenv("IGDB_CLIENT_SECRET"),
		PriceChartingToken: strings.TrimSpace(os.Getenv("PRICECHARTING_TOKEN")),
		EbayClientID:       strings.TrimSpace(os.Getenv("EBAY_CLIENT_ID")),
		EbayClientSecret:   strings.TrimSpace(os.Getenv("EBAY_CLIENT_SECRET")),
		EbayMarketplace:    getenv("EBAY_MARKETPLACE", "EBAY_US"),
		TheGamesDBAPIKey:   strings.TrimSpace(os.Getenv("THEGAMESDB_API_KEY")),
		LaunchBoxEnabled:   truthy(getenv("LAUNCHBOX_ENABLED", "1")),
		MusicBrainzContact: strings.TrimSpace(os.Getenv("MUSICBRAINZ_CONTACT")),
		TMDBAPIKey:         strings.TrimSpace(os.Getenv("TMDB_API_KEY")),
	}
	if strings.TrimSpace(cfg.AppPassword) == "" {
		return Config{}, fmt.Errorf("APP_PASSWORD is required")
	}
	return cfg, nil
}

func (c Config) IGDBConfigured() bool {
	return c.IGDBClientID != "" && c.IGDBClientSecret != ""
}

func (c Config) PriceChartingConfigured() bool {
	return c.PriceChartingToken != ""
}

func (c Config) EbayConfigured() bool {
	return c.EbayClientID != "" && c.EbayClientSecret != ""
}

func (c Config) PricesConfigured() bool {
	return c.EbayConfigured() || c.PriceChartingConfigured()
}

func (c Config) TMDBConfigured() bool {
	return c.TMDBAPIKey != ""
}

func (c Config) TGDBConfigured() bool {
	return c.TheGamesDBAPIKey != ""
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
