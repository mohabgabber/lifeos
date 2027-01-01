package fixtures

import (
	musicmodel "lifeos/backend/music/model"
	"time"
)

func DemoConnect(now time.Time) (*musicmodel.ConnectHub, musicmodel.ConnectState) {
	h := &musicmodel.ConnectHub{Devices: map[string]musicmodel.ConnectedDevice{"pc": {Label: "Windows PC", Seen: now}, "phone": {Label: "Android", Seen: now}}, Receipts: map[string]string{}}
	s := musicmodel.ConnectState{Queue: musicmodel.MusicQueue{IDs: []string{"same", "same", "last"}, Entries: []string{"first", "second", "third"}, Repeat: "off", Position: 15}, Speed: 1, Volume: .5, Duration: 120}
	h.Publish("pc", s, now)
	return h, s
}
