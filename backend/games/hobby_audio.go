package games

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"lifeos/backend/internal/platform"
	musicmodel "lifeos/backend/music/model"
	"math"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

var speechAlphabet = regexp.MustCompile(`^[A-Z0-9]{1,32}$`)

var audioSlots = make(chan struct{}, 1)

func morseLesson(a platform.AppRequest, q HobbyRequest) (any, error) {
	if !speechAlphabet.MatchString(q.Name) || q.Ply < 8 || q.Ply > 40 || q.Increment < 1 || q.Increment > 6 || q.Minutes < 1 || q.Minutes > 3 {
		return nil, platform.Bad("Check lesson settings")
	}
	select {
	case audioSlots <- struct{}{}:
		defer func() { <-audioSlots }()
	default:
		return nil, platform.Problem{Code: 503, Text: "Another lesson is being prepared"}
	}
	const sample = 22050
	unit := 1200 / q.Ply
	alphabet := "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	codes := strings.Fields(".- -... -.-. -.. . ..-. --. .... .. .--- -.- .-.. -- -. --- .--. --.- .-. ... - ..- ...- .-- -..- -.-- --.. ----- .---- ..--- ...-- ....- ..... -.... --... ---.. ----.")
	ctx, cancel := context.WithTimeout(a.Ctx, 16*time.Second)
	defer cancel()
	voice := map[rune][]byte{}
	var pcm bytes.Buffer
	silence := func(ms int) { pcm.Write(make([]byte, ms*sample/1000*2)) }
	for _, c := range q.Name {
		if voice[c] == nil {
			wav, e := exec.CommandContext(ctx, "espeak-ng", "--stdout", "-v", "en-us", "-s", "145", string(c)).Output()
			if e != nil || len(wav) < 44 || string(wav[:4]) != "RIFF" || binary.LittleEndian.Uint32(wav[24:]) != sample {
				return nil, platform.Problem{Code: 503, Text: "Voice unavailable"}
			}
			voice[c] = wav[44:]
		}
		for repeat := 0; repeat < q.Minutes; repeat++ {
			for _, mark := range codes[strings.IndexRune(alphabet, c)] {
				ticks := unit * sample / 1000
				if mark == '-' {
					ticks *= 3
				}
				for j := 0; j < ticks; j++ {
					v := int16(8000 * math.Sin(2*math.Pi*620*float64(j)/sample) * float64(min(j, ticks-j, 120)) / 120)
					pcm.WriteByte(byte(v))
					pcm.WriteByte(byte(v >> 8))
				}
				silence(unit)
			}
			silence(3 * unit)
		}
		silence(q.Increment * 1000)
		pcm.Write(voice[c])
		silence(600)
	}
	var out bytes.Buffer
	put := func(i int) { binary.Write(&out, binary.LittleEndian, uint32(i)) }
	out.WriteString("RIFF")
	put(36 + pcm.Len())
	out.WriteString("WAVEfmt ")
	put(16)
	put(65537)
	put(sample)
	put(sample * 2)
	put(16<<16 | 2)
	out.WriteString("data")
	put(pcm.Len())
	out.Write(pcm.Bytes())
	content := out.Bytes()
	key := fmt.Sprintf("%x", sha256.Sum256(content))
	x, e := a.Personal("track", key)
	if e != nil {
		return nil, e
	}
	if x.Version > 0 {
		return platform.Fields{"id": x.ID}, nil
	}
	x, e = a.Save(x, musicmodel.Recording{MusicTags: musicmodel.MusicTags{Artist: "Hobbies", Album: "Morse lessons", Title: fmt.Sprintf("Recall · %d WPM · %s", q.Ply, q.Name), Duration: float64(pcm.Len()) / (sample * 2)}})
	if e != nil {
		return nil, e
	}
	f, e := a.BeginFile(x.ID, "original", key, int64(len(content)))
	if e != nil {
		return nil, e
	}
	for len(content) > 0 {
		n := min(int(platform.AppChunk), len(content))
		if e = a.WriteFile(f, content[:n]); e != nil {
			return nil, e
		}
		f.Received += int64(n)
		content = content[n:]
	}
	if e = a.PublishFile(f, "audio/wav", key); e != nil {
		return nil, e
	}
	return platform.Fields{"id": x.ID}, a.Check()
}
