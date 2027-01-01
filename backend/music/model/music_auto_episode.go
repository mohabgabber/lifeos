package model

import (
	"time"
)

func shouldKeepRelease(cfg PodcastConfig, published string) bool {
	if !cfg.Auto || cfg.AutoSince.IsZero() || cfg.Checked == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, published)
	return err == nil && !t.Before(cfg.AutoSince)
}
