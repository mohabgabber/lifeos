package journal

import (
	"bytes"
	"compress/zlib"
	"context"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

const diaryMediaLimit = 25 << 20

// The native recorder emits a canonical PCM16 mono WAV at 16 kHz. Reject
// other containers before they reach either a decoder or the private worker.
func diaryFormat(data []byte) string {
	if len(data) == 0 || len(data) > diaryMediaLimit {
		return ""
	}
	if len(data) >= 44+32000 && string(data[:4]) == "RIFF" && string(data[8:16]) == "WAVEfmt " &&
		string(data[36:40]) == "data" {
		le := binary.LittleEndian
		if int(le.Uint32(data[4:])) == len(data)-8 && le.Uint32(data[16:]) == 16 &&
			le.Uint16(data[20:]) == 1 && le.Uint16(data[22:]) == 1 &&
			le.Uint32(data[24:]) == 16000 && le.Uint32(data[28:]) == 32000 &&
			le.Uint16(data[32:]) == 2 && le.Uint16(data[34:]) == 16 &&
			int(le.Uint32(data[40:])) == len(data)-44 && len(data)%2 == 0 &&
			len(data)-44 <= 600*32000 {
			return "audio/wav"
		}
		return ""
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err == nil && (kind == "jpeg" || kind == "png" || kind == "webp") && cfg.Width > 0 && cfg.Height > 0 &&
		cfg.Width <= 16000 && cfg.Height <= 16000 && int64(cfg.Width)*int64(cfg.Height) <= 48000000 {
		return "image/" + kind
	}
	return ""
}

func diaryUpload(a platform.AppRequest, r *http.Request) (any, error) {
	var in struct {
		Mime  string `json:"mime"`
		Bytes []byte `json:"bytes"`
	}
	if err := platform.Decode(r, &in); err != nil {
		return nil, err
	}
	mime := diaryFormat(in.Bytes)
	if mime == "" || mime != in.Mime {
		return nil, platform.Bad("Use a JPEG, PNG or WebP up to 25 MiB, or record up to 10 minutes")
	}
	file := diaryMedia{ID: platform.RandomID(), Mime: mime, Size: len(in.Bytes)}
	x, err := a.Save(platform.AppItem{ID: file.ID, Kind: "media", Audience: "private"}, file)
	if err != nil {
		return nil, err
	}
	data := in.Bytes
	if mime == "audio/wav" {
		if encoded := DiaryCompress(data); len(encoded) < len(data) {
			data, mime = encoded, diaryPacked
		}
	}
	if err = platform.StoreAppAsset(a, x.ID, "attachment", mime, data); err != nil {
		return nil, err
	}
	return file, nil
}

func DiaryRead(a platform.AppRequest, id string) ([]byte, string, error) {
	if _, err := diaryItem(a, id, "media", false); err != nil {
		return nil, "", err
	}
	var f platform.AppFile
	err := a.Tx.QueryRowContext(a.Ctx, `SELECT id,mime,total,checksum FROM lifeos_file WHERE app='diary' AND owner=$1 AND item=$2 AND slot='attachment' AND checksum<>'' AND received=total`, a.ID, id).Scan(&f.ID, &f.Mime, &f.Size, &f.Checksum)
	if err != nil {
		return nil, "", err
	}
	if f.Size < 1 || f.Size > diaryMediaLimit {
		return nil, "", platform.Missing
	}
	raw, hash, err := a.ReadSealedParts(f, diaryMediaLimit)
	if err != nil {
		return nil, "", err
	}
	if hash != f.Checksum {
		return nil, "", platform.Missing
	}
	if f.Mime == diaryPacked {
		restored, err := DiaryRestore(raw)
		return restored, "audio/wav", err
	}
	return raw, f.Mime, nil
}

// The first request queues the recording. Further polls read the same job,
// including across restarts, without holding a database transaction during STT.
func diaryTranscribe(a platform.AppRequest, id string, retry bool) (any, error) {
	x, err := diaryItem(a, id, "media", true)
	if err != nil {
		return nil, err
	}
	var media diaryMedia
	if err = json.Unmarshal(x.Data, &media); err != nil {
		return nil, err
	}
	if media.Mime != "audio/wav" {
		return nil, platform.Bad("Choose a voice recording")
	}
	var state string
	var sealed []byte
	err = a.Tx.QueryRowContext(a.Ctx, "SELECT status,sealed FROM lifeos_diary_transcription WHERE media=$1 AND owner=$2", id, a.ID).Scan(&state, &sealed)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && retry && state == "failed") {
		if os.Getenv("DIARY_STT_URL") == "" {
			return nil, platform.Problem{Code: 503, Text: "Transcription is unavailable. Your voice recording is safe."}
		}
		_, err = a.Tx.ExecContext(a.Ctx, `INSERT INTO lifeos_diary_transcription(owner,media,status) VALUES($1,$2,'queued') ON CONFLICT(media) DO UPDATE SET status='queued',available=now() WHERE lifeos_diary_transcription.status='failed'`, a.ID, id)
		state = "queued"
	}
	if err != nil {
		return nil, err
	}
	result := platform.Fields{"status": state}
	if state == "ready" {
		raw, err := platform.AppSeal(a.App, a.ID, "transcript/"+id, sealed, false)
		if err != nil {
			return nil, err
		}
		result["text"] = string(raw)
	}
	return result, nil
}

func DiaryWorker(s *platform.Server, ctx context.Context) {
	nextSweep := time.Time{}
	for ctx.Err() == nil {
		if time.Now().After(nextSweep) {
			// Only abandoned uploads are subject to expiry. Linking them during
			// save takes a row lock and clears their eligibility atomically.
			_, _ = s.Db.ExecContext(ctx, `DELETE FROM lifeos_item WHERE app='diary' AND kind='media' AND parent='' AND created < now()-interval '1 day'`)
			nextSweep = time.Now().Add(time.Hour)
		}
		if endpoint := os.Getenv("DIARY_STT_URL"); endpoint != "" && DiaryJob(s, ctx, endpoint) {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}

func DiaryJob(s *platform.Server, ctx context.Context, endpoint string) bool {
	var id, owner string
	lease := platform.RandomID()
	err := s.Db.QueryRowContext(ctx, `UPDATE lifeos_diary_transcription SET status='working', lease=$1,available=now()+interval '4 minutes'
 WHERE media=(SELECT media FROM lifeos_diary_transcription WHERE status IN ('queued','working') AND available<=now() ORDER BY available LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING media,owner`, lease).Scan(&id, &owner)
	if err != nil {
		return false
	}
	sealed, err := DiarySpeech(s, ctx, endpoint, owner, id)
	status := "ready"
	if err != nil {
		status = "failed"
		sealed = nil
	}
	// A late response after deletion or another worker's lease cannot recreate a job.
	_, err = s.Db.ExecContext(ctx, `UPDATE lifeos_diary_transcription SET status=$3,sealed=$4,lease='' WHERE media=$1 AND lease=$2`, id, lease, status, sealed)
	return err == nil
}

func DiarySpeech(s *platform.Server, ctx context.Context, endpoint, owner, id string) ([]byte, error) {
	// A deployment mistake must not forward private recordings to a public
	// host or inherited HTTP proxy. The only remote service is Compose's
	// isolated worker. Numeric loopback is also allowed for local installs.
	target, err := url.Parse(endpoint)
	if err != nil || target.Scheme != "http" || target.User != nil {
		return nil, platform.Forbidden
	}
	if addr, err := netip.ParseAddr(target.Hostname()); target.Hostname() != "diary-stt" && (err != nil || !addr.IsLoopback()) {
		return nil, platform.Forbidden
	}
	tx, err := s.Db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// A queued job can outlive its device session. Recheck account access
	// without creating a grant or unlocking any user-facing request.
	var allowed bool
	err = tx.QueryRowContext(ctx, `SELECT m.active AND (m.role='owner' OR coalesce(p.enabled,NOT coalesce(l.restricted,false)))
       FROM members m LEFT JOIN lifeos_access l ON l.member=m.id
       LEFT JOIN lifeos_app_policy p ON p.member=m.id AND p.app='diary'
       WHERE m.id=$1`, owner).Scan(&allowed)
	if err != nil {
		return nil, err
	}
	if !allowed {
		return nil, platform.Forbidden
	}
	a := platform.AppRequest{Ctx: ctx, Tx: tx, AppSession: platform.AppSession{Member: platform.Member{ID: owner}, App: "diary"}}
	data, mime, err := DiaryRead(a, id)
	if err != nil {
		return nil, err
	}
	if mime != "audio/wav" || diaryFormat(data) != mime {
		return nil, platform.Missing
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mime)
	client := http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 180 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Text string `json:"text"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out) != nil || strings.TrimSpace(out.Text) == "" || len(out.Text) > 100000 {
		return nil, errors.New("transcription unavailable")
	}
	return platform.AppSeal(a.App, owner, "transcript/"+id, []byte(out.Text), true)
}

// Keep the UI and worker on standard WAV. For storage only, split the low
// and high bytes of consecutive PCM differences into separate compressible
// streams. Plain WAV is retained whenever the packed form would be larger.
const diaryPacked = "application/x-lifeos-diary-pcm-delta-v1"

func DiaryCompress(wav []byte) []byte {
	samples := (len(wav) - 44) / 2
	buf := make([]byte, len(wav))
	copy(buf, wav[:44])
	var previous uint16
	for i := 0; i < samples; i++ {
		value := binary.LittleEndian.Uint16(wav[44+2*i:])
		delta := value - previous
		buf[44+i], buf[44+samples+i] = byte(delta), byte(delta>>8)
		previous = value
	}
	var out bytes.Buffer
	w, _ := zlib.NewWriterLevel(&out, zlib.BestSpeed)
	_, _ = w.Write(buf)
	_ = w.Close()
	return out.Bytes()
}

func DiaryRestore(data []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	buf, err := io.ReadAll(io.LimitReader(r, 600*32000+45))
	if err != nil || diaryFormat(buf) != "audio/wav" {
		return nil, platform.Missing
	}
	samples := (len(buf) - 44) / 2
	wav := make([]byte, len(buf))
	copy(wav, buf[:44])
	var value uint16
	for i := 0; i < samples; i++ {
		value += uint16(buf[44+i]) | uint16(buf[44+samples+i])<<8
		binary.LittleEndian.PutUint16(wav[44+2*i:], value)
	}
	return wav, nil
}
