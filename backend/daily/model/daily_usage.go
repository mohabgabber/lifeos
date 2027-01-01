package model

import (
	"time"
)

// Each row compares observations against the current allowance. An absent
// package is unknown: Android can return a partial or truncated breakdown.
type DailyAppTime struct {
	Package                        string    `json:"package"`
	Category                       string    `json:"category,omitempty"`
	CategoryID                     string    `json:"categoryId,omitempty"`
	BudgetID                       string    `json:"budgetId,omitempty"`
	Limit                          float64   `json:"limit,omitempty"`
	Minutes                        float64   `json:"minutes"`
	Launches                       int       `json:"launches"`
	Today                          *float64  `json:"today,omitempty"`
	Days                           int       `json:"days"`
	Complete                       int       `json:"complete"`
	Over                           int       `json:"over"`
	Earlier                        float64   `json:"earlier"`
	Recent                         float64   `json:"recent"`
	EarlierDays                    int       `json:"earlierDays"`
	RecentDays                     int       `json:"recentDays"`
	CategoryChanged, BudgetChanged time.Time `json:"-"`
	WeekDays, WeekOver             int       `json:"-"`
}

type DailyUsageReview struct {
	Apps   []*DailyAppTime   `json:"apps"`
	Window int               `json:"window"`
	Review *DailyLimitReview `json:"review,omitempty"`
}

type DailyLimitReview struct {
	Package string  `json:"package"`
	Limit   float64 `json:"limit"`
	Days    int     `json:"days"`
	Over    int     `json:"over"`
	From    string  `json:"from"`
	To      string  `json:"to"`
}
