package service

import (
	"hash/crc32"
	homemodel "lifeos/backend/home/model"
	profileservice "lifeos/backend/profile/service"
	"time"
)

func QuoteForDay(memberID string, p profileservice.Preferences, now time.Time) *homemodel.HomeQuote {
	zone := p.TimeZone
	if p.WeatherCity != nil {
		zone = p.WeatherCity.Zone
	}
	if loc, err := time.LoadLocation(zone); err == nil {
		now = now.In(loc)
	}
	// A stable daily draw for this member, including across devices and refreshes.
	n := crc32.ChecksumIEEE([]byte(memberID + "/" + now.Format(time.DateOnly)))
	return &homemodel.Reflections[int(n%uint32(len(homemodel.Reflections)))]
}
