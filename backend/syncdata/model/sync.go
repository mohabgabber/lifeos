package model

import (
	"time"
)

type FinanceSync struct {
	ScanWrites     bool      `json:"scanWrites"`
	AccountWrites  bool      `json:"accountWrites"`
	PlanWrites     bool      `json:"planWrites"`
	ScheduleWrites bool      `json:"scheduleWrites"`
	Cursor         string    `json:"cursor"`
	DeviceID       string    `json:"deviceId"`
	MemberID       string    `json:"memberId"`
	Scope          string    `json:"scope"`
	LeaseUntil     time.Time `json:"leaseUntil"`
}
