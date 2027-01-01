package model

import (
	dailymodel "lifeos/backend/daily/model"
)

type PortableLayout struct {
	Widgets   []string              `json:"widgets"`
	Rules     []PortableAlert       `json:"rules"`
	Daily     map[string]string     `json:"daily,omitempty"`
	Intervals *dailymodel.FocusPlan `json:"intervals,omitempty"`
}

type PortableAlert struct {
	App, Event string
	Channels   NotificationRule
}
