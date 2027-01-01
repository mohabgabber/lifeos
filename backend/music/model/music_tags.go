package model

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// Only inspect the bounded start of a master. No bytes from a metadata length
// are allocated until its declared size fits the supplied buffer.
type MusicTags struct {
	Title       string   `json:"title"`
	Artist      string   `json:"artist,omitempty"`
	Album       string   `json:"album,omitempty"`
	AlbumArtist string   `json:"albumArtist,omitempty"`
	Composer    string   `json:"composer,omitempty"`
	Genre       string   `json:"genre,omitempty"`
	Lyrics      string   `json:"lyrics,omitempty"`
	Date        string   `json:"date,omitempty"`
	Sort        string   `json:"sort,omitempty"`
	SortArtist  string   `json:"sortArtist,omitempty"`
	SortAlbum   string   `json:"sortAlbum,omitempty"`
	Disc        int      `json:"disc,omitempty"`
	Track       int      `json:"track,omitempty"`
	Duration    float64  `json:"duration,omitempty"`
	Bitrate     int      `json:"bitrate,omitempty"`
	Lossless    bool     `json:"lossless,omitempty"`
	Gain        *float64 `json:"gain,omitempty"`
	Peak        float64  `json:"peak,omitempty"`
	AlbumGain   *float64 `json:"albumGain,omitempty"`
	AlbumPeak   float64  `json:"albumPeak,omitempty"`
	Cover       []byte   `json:"-"`
}

func (m MusicTags) Valid() bool {
	for _, s := range []string{m.Title, m.Artist, m.Album, m.AlbumArtist, m.Composer, m.Genre, m.Sort, m.SortAlbum, m.SortArtist, m.Date} {
		if len(s) > 512 || strings.ContainsRune(s, 0) {
			return false
		}
	}
	return strings.TrimSpace(m.Title) != "" && len(m.Lyrics) <= 128<<10 && m.Track >= 0 && m.Track <= 99999 && m.Disc >= 0 && m.Disc <= 999
}

func MusicImage(b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/png", "image/jpeg", "image/webp":
		return t
	}
	return ""
}

func (m *MusicTags) picture(raw []byte) {
	if len(raw) > 0 && len(raw) <= 4<<20 && MusicImage(raw) != "" {
		m.Cover = raw
	}
}

func (m *MusicTags) Field(k, v string) {
	v = strings.TrimSpace(strings.ReplaceAll(v, "\x00", " "))
	if v == "" || len(v) > 128<<10 {
		return
	}
	k = strings.ToUpper(k)
	if len(v) > 512 && k != "LYRICS" && k != "USLT" && k != "UNSYNCEDLYRICS" {
		return
	}
	count := func(limit int) int {
		value, _, _ := strings.Cut(v, "/")
		n, _ := strconv.Atoi(strings.TrimSpace(value))
		if n > 0 && n <= limit {
			return n
		}
		return 0
	}
	switch k {
	case "TIT2", "TITLE", "INAM", "©NAM":
		m.Title = v
	case "TALB", "ALBUM", "IPRD", "©ALB":
		m.Album = v
	case "TPE1", "ARTIST", "IART", "©ART":
		m.Artist = v
	case "TPE2", "ALBUMARTIST", "ALBUM ARTIST", "AART":
		m.AlbumArtist = v
	case "TCOM", "COMPOSER", "©WRT":
		m.Composer = v
	case "TCON", "GENRE", "IGNR", "©GEN":
		m.Genre = v
	case "TDRC", "TYER", "DATE", "YEAR", "ICRD", "©DAY":
		m.Date = v
	case "TRCK", "TRACK", "TRACKNUMBER", "ITRK":
		m.Track = count(99999)
	case "TPOS", "DISCNUMBER", "DISC":
		m.Disc = count(999)
	case "TSOT", "TITLESORT", "SONM":
		m.Sort = v
	case "TSOP", "ARTISTSORT", "SOAR":
		m.SortArtist = v
	case "TSOA", "ALBUMSORT", "SOAL":
		m.SortAlbum = v
	case "USLT", "LYRICS", "UNSYNCEDLYRICS", "©LYR":
		m.Lyrics = v
	case "REPLAYGAIN_TRACK_GAIN", "REPLAYGAIN_ALBUM_GAIN":
		g, e := strconv.ParseFloat(strings.Fields(v)[0], 64)
		if e == nil && g <= 20 && g >= -40 {
			if k == "REPLAYGAIN_ALBUM_GAIN" {
				m.AlbumGain = &g
			} else {
				m.Gain = &g
			}
		}
	case "REPLAYGAIN_TRACK_PEAK", "REPLAYGAIN_ALBUM_PEAK":
		peak, e := strconv.ParseFloat(v, 64)
		if e == nil && peak > 0 && peak <= 16 {
			if k == "REPLAYGAIN_ALBUM_PEAK" {
				m.AlbumPeak = peak
			} else {
				m.Peak = peak
			}
		}
	}
}

func id3Text(enc byte, p []byte) string {
	if len(p) > 256<<10 {
		return ""
	}
	if enc == 0 && !utf8.Valid(p) {
		r := make([]rune, len(p))
		for i, c := range p {
			r[i] = rune(c)
		}
		return string(r)
	}
	if enc == 1 || enc == 2 {
		var order binary.ByteOrder = binary.BigEndian
		if bytes.HasPrefix(p, []byte{0xff, 0xfe}) {
			order = binary.LittleEndian
			p = p[2:]
		} else if bytes.HasPrefix(p, []byte{0xfe, 0xff}) {
			p = p[2:]
		}
		units := make([]uint16, len(p)/2)
		for i := range units {
			units[i] = order.Uint16(p[2*i:])
		}
		return string(utf16.Decode(units))
	}
	return strings.ToValidUTF8(string(p), "")
}

func afterText(p []byte, enc byte) []byte {
	step := 1
	if enc == 1 || enc == 2 {
		step = 2
	}
	for i := 0; i+step <= len(p); i += step {
		if p[i] == 0 && (step == 1 || p[i+1] == 0) {
			return p[i+step:]
		}
	}
	return nil
}

func syncSafe(p []byte) int {
	return int(p[0]&127)<<21 | int(p[1]&127)<<14 | int(p[2]&127)<<7 | int(p[3]&127)
}

func (m *MusicTags) id3(p []byte) int {
	if len(p) < 10 || string(p[:3]) != "ID3" {
		return 0
	}
	end := syncSafe(p[6:10]) + 10
	v := p[3]
	if v < 3 || v > 4 {
		return end
	}
	data := p[10:min(end, len(p))]
	if p[5]&0x40 != 0 && len(data) >= 4 {
		n := int(binary.BigEndian.Uint32(data)) + 4
		if v == 4 {
			n = syncSafe(data)
		}
		if n > len(data) {
			return end
		}
		data = data[n:]
	}
	for i := 0; i < 1024 && len(data) >= 10 && data[0] != 0; i++ {
		name := string(data[:4])
		n := int(binary.BigEndian.Uint32(data[4:8]))
		if v == 4 {
			n = syncSafe(data[4:8])
		}
		if n <= 0 || n > len(data)-10 {
			break
		}
		f := data[10 : 10+n]
		data = data[10+n:]
		switch {
		case name == "APIC":
			start := afterText(f[1:], 0)
			if len(start) > 1 {
				m.picture(afterText(start[1:], f[0]))
			}
		case name == "USLT" && len(f) > 4:
			m.Field(name, id3Text(f[0], afterText(f[4:], f[0])))
		case name == "TXXX":
			k, val, _ := strings.Cut(id3Text(f[0], f[1:]), "\x00")
			m.Field(k, val)
		case name[0] == 'T':
			m.Field(name, id3Text(f[0], f[1:]))
		}
	}
	return end
}

func (m *MusicTags) flacPicture(p []byte) {
	if len(p) < 4 {
		return
	}
	p = p[4:]
	for range 2 {
		if len(p) < 4 {
			return
		}
		n := int(binary.BigEndian.Uint32(p))
		if n > len(p)-4 {
			return
		}
		p = p[n+4:]
	}
	if len(p) < 20 {
		return
	}
	n := int(binary.BigEndian.Uint32(p[16:]))
	if n <= len(p)-20 {
		m.picture(p[20 : 20+n])
	}
}

func (m *MusicTags) comments(p []byte) {
	if len(p) < 8 {
		return
	}
	offset := 4 + int(binary.LittleEndian.Uint32(p))
	if offset > len(p)-4 {
		return
	}
	total := int(binary.LittleEndian.Uint32(p[offset:]))
	p = p[offset+4:]
	for i := 0; i < min(2048, total) && len(p) >= 4; i++ {
		n := int(binary.LittleEndian.Uint32(p))
		if n > len(p)-4 {
			return
		}
		field := p[4 : 4+n]
		p = p[4+n:]
		key, value, ok := bytes.Cut(field, []byte("="))
		if !ok || len(key) > 80 {
			continue
		}
		if strings.EqualFold(string(key), "METADATA_BLOCK_PICTURE") {
			if raw, e := base64.StdEncoding.DecodeString(string(value)); e == nil {
				m.flacPicture(raw)
			}
		} else if len(value) <= 128<<10 {
			m.Field(string(key), strings.ToValidUTF8(string(value), ""))
		}
	}
}

func (m *MusicTags) flac(p []byte) {
	for i := 0; i < 512 && len(p) >= 4; i++ {
		typ := p[0]
		n := int(binary.BigEndian.Uint32(p) & 0xffffff)
		if n > len(p)-4 {
			return
		}
		f := p[4 : 4+n]
		p = p[4+n:]
		switch typ & 127 {
		case 0:
			if len(f) >= 18 {
				info := binary.BigEndian.Uint64(f[10:18])
				if rate := info >> 44; rate > 0 {
					m.Duration = float64(info&((1<<36)-1)) / float64(rate)
				}
			}
		case 4:
			m.comments(f)
		case 6:
			m.flacPicture(f)
		}
		if typ&128 != 0 {
			return
		}
	}
}

func (m *MusicTags) wav(p []byte) {
	var rate uint32
	for len(p) >= 8 {
		k := string(p[:4])
		n := int(binary.LittleEndian.Uint32(p[4:]))
		if k == "data" && rate != 0 {
			m.Duration = float64(n) / float64(rate)
			return
		}
		p = p[8:]
		if n > len(p) {
			return
		}
		b := p[:n]
		if k == "fmt " && n >= 12 {
			rate = binary.LittleEndian.Uint32(b[8:])
			format := binary.LittleEndian.Uint16(b)
			m.Lossless = format == 1 || format == 3 || format == 65534
		}
		if k == "LIST" && n >= 4 && string(b[:4]) == "INFO" {
			b = b[4:]
			for len(b) >= 8 {
				size := int(binary.LittleEndian.Uint32(b[4:]))
				if size > len(b)-8 {
					break
				}
				m.Field(string(b[:4]), id3Text(0, b[8:8+size]))
				b = b[min(len(b), 8+size+size%2):]
			}
		}
		if k == "id3 " || k == "ID3 " {
			m.id3(b)
		}
		p = p[min(len(p), n+n%2):]
	}
}

func (m *MusicTags) mp4(p []byte, depth int, inside bool) {
	if depth > 6 {
		return
	}
	for len(p) >= 8 {
		n := int(binary.BigEndian.Uint32(p))
		if n < 8 || n > len(p) {
			return
		}
		k := id3Text(0, p[4:8])
		data := p[8:n]
		p = p[n:]
		if inside && len(data) >= 16 && string(data[4:8]) == "data" {
			data = data[16:]
			if k == "covr" {
				m.picture(data)
			} else if (k == "trkn" || k == "disk") && len(data) > 3 {
				value := int(binary.BigEndian.Uint16(data[2:4]))
				if k == "trkn" {
					m.Track = value
				} else {
					m.Disc = min(value, 999)
				}
			} else if len(data) <= 128<<10 {
				m.Field(k, id3Text(3, data))
			}
			continue
		}
		switch k {
		case "moov", "udta", "ilst":
			m.mp4(data, depth+1, k == "ilst")
		case "meta":
			if len(data) > 4 {
				m.mp4(data[4:], depth+1, false)
			}
		case "mvhd":
			if len(data) >= 20 && data[0] == 0 {
				rate := binary.BigEndian.Uint32(data[12:])
				if rate > 0 {
					m.Duration = float64(binary.BigEndian.Uint32(data[16:])) / float64(rate)
				}
			}
		}
	}
}

func InspectAudio(header []byte, size int64) (MusicTags, string) {
	var m MusicTags
	mime := ""
	offset := m.id3(header)
	if offset > len(header) {
		return m, ""
	}
	p := header[offset:]
	switch {
	case len(p) >= 42 && string(p[:4]) == "fLaC":
		mime = "audio/flac"
		m.Lossless = true
		m.flac(p[4:])
	case len(p) > 44 && string(p[:4]) == "RIFF" && string(p[8:12]) == "WAVE":
		mime = "audio/wav"
		m.wav(p[12:])
	case len(p) > 32 && string(p[:4]) == "OggS":
		head := p[:min(4096, len(p))]
		if !bytes.Contains(head, []byte("vorbis")) && !bytes.Contains(head, []byte("OpusHead")) {
			return m, ""
		}
		mime = "audio/ogg"
		for _, marker := range []string{"\x03vorbis", "OpusTags"} {
			if _, fields, ok := bytes.Cut(p, []byte(marker)); ok {
				m.comments(fields)
				break
			}
		}
	case len(p) > 16 && string(p[4:8]) == "ftyp" && int64(binary.BigEndian.Uint32(p)) <= size:
		if string(p[8:12]) != "M4A " && (!bytes.Contains(p, []byte("soun")) || bytes.Contains(p, []byte("vide"))) {
			return m, ""
		}
		mime = "audio/mp4"
		m.Lossless = bytes.Contains(p, []byte("alac"))
		m.mp4(p, 0, false)
	case len(p) > 7 && p[0] == 0xff && p[1]&0xf6 == 0xf0:
		mime = "audio/aac"
	case len(p) > 4 && p[0] == 0xff && p[1]&0xe0 == 0xe0 && p[1]&6 != 0:
		mime = "audio/mpeg"
		if p[1]&0x1e == 0x1a {
			m.Bitrate = []int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}[p[2]>>4]
			if m.Bitrate > 0 {
				m.Duration = float64(size-int64(offset)) * 8 / float64(m.Bitrate*1000)
			}
		}
	}
	if m.Duration > 0 && m.Bitrate == 0 {
		m.Bitrate = int(float64(size) * 8 / m.Duration / 1000)
	}
	return m, mime
}
