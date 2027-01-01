package model

import (
	"net/url"
	"strings"
)

type BrowserReceipt struct {
	Key, Signature, Job, Device string
	At                          int64
}

type BrowserReference struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	Assignment string `json:"assignment"`
	URL        string `json:"url"`
	Text       string `json:"text"`
}

type BrowserActionInput struct {
	Member, Device, Key, Kind, Title, Text, URL, Assignment, Due, Zone string
	Start, End                                                         int64
	Version                                                            int
	Command                                                            string
	Minutes                                                            int
}

func MustBrowserHost(address string) string {
	u, _ := url.Parse(address)
	return strings.ToLower(u.Hostname())
}
