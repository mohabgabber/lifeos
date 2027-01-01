package media

import (
	mediamodel "lifeos/backend/media/model"
	"testing"
)

func TestYouTubeLinks(t *testing.T) {
	for _, link := range []string{"https://youtube.com/watch?v=example0001&t=9", "https://m.youtube.com/shorts/example0001", "https://youtu.be/example0001?si=a", "music.youtube.com/watch?v=example0001", "https://www.youtube.com/live/example0001"} {
		j, e := mediamodel.YoutubeLink(link)
		if e != nil || j.Source != "example0001" || j.Playlist {
			t.Fatal(link, e)
		}
	}
	for _, link := range []string{"https://youtube.com.evil.test/watch?v=example0001", "https://youtube.com@localhost/watch?v=example0001", "http://127.0.0.1/playlist?list=example0001", "https://youtube.com/random?list=example0001", "https://youtu.be/sample", "file:///etc/hosts", "https://youtube.com/watch?v=example0001&list=../../unsafe"} {
		if _, e := mediamodel.YoutubeLink(link); e == nil {
			t.Fatal("accepted", link)
		}
	}
}
