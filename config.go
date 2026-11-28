package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Config struct {
	// Listen is the IP:PORT the HTTP server binds to.
	Listen string `yaml:"listen"`
	// Interval between upstream refreshes (Go duration, e.g. "30m", "1h").
	IntervalRaw string        `yaml:"interval"`
	Interval    time.Duration `yaml:"-"`
	// UserAgent sent with every upstream request.
	UserAgent string `yaml:"user_agent"`
	// BaseURL of the site (no trailing slash).
	BaseURL string `yaml:"base_url"`
	// MaxItems is how many of the most recently published games go into the feed.
	MaxItems int `yaml:"max_items"`
	// PublicURL is where this service is reachable from outside (optional, used for the feed's self link).
	PublicURL string `yaml:"public_url"`
	// Timezone the site stamps its upload file names in.
	TimezoneRaw string         `yaml:"timezone"`
	Timezone    *time.Location `yaml:"-"`
	// Timeout for each upstream request (Go duration).
	TimeoutRaw string        `yaml:"timeout"`
	Timeout    time.Duration `yaml:"-"`
}

func LoadConfig(path string) (*Config, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	c := &Config{
		Listen:      "0.0.0.0:8080",
		IntervalRaw: "30m",
		UserAgent:   "nativeports-ao-rss/1.0",
		BaseURL:     "https://nativeport.com.ao",
		MaxItems:    30,
		TimezoneRaw: "Africa/Luanda",
		TimeoutRaw:  "60s",
	}
	if err := yaml.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if c.Interval, err = time.ParseDuration(c.IntervalRaw); err != nil {
		return nil, fmt.Errorf("interval: %w", err)
	}
	if c.Interval < time.Minute {
		return nil, fmt.Errorf("interval must be at least 1m, got %s", c.Interval)
	}
	if c.Timeout, err = time.ParseDuration(c.TimeoutRaw); err != nil {
		return nil, fmt.Errorf("timeout: %w", err)
	}
	if c.Timezone, err = time.LoadLocation(c.TimezoneRaw); err != nil {
		return nil, fmt.Errorf("timezone: %w", err)
	}
	if c.MaxItems <= 0 || c.MaxItems > 300 {
		return nil, fmt.Errorf("max_items must be between 1 and 300")
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	c.PublicURL = strings.TrimRight(c.PublicURL, "/")
	return c, nil
}
