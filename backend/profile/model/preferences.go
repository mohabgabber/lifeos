package model

import (
	"regexp"
)

var LauncherApps = []string{"finance", "cinema", "music", "health", "mind", "daily", "hobbies", "atlas", "toolbox", "research", "learning", "diary", "careers", "shield", "mesh", "markets", "projects", "forecasts", "settings"}

var PreferenceAccent = regexp.MustCompile("^#[0-9a-fA-F]{6}$")

var PreferenceThemes = []string{"dark", "light", "system", "obsidian", "nordic", "graphite"}
