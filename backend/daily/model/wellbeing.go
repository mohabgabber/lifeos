package model

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/jpeg"
	"lifeos/backend/internal/platform"
	"net/http"
	"os"
	"time"
)

type CoachMemo struct {
	Key     string    `json:"key"`
	Result  string    `json:"result"`
	Created time.Time `json:"created"`
}

func CoachConfigured() bool {
	account := os.Getenv("LIFEOS_CF_ACCOUNT")
	_, err := hex.DecodeString(account)
	return os.Getenv("LIFEOS_CF_FREE_ONLY") == "1" && len(account) == 32 && err == nil && len(os.Getenv("LIFEOS_CF_TOKEN")) >= 20
}

func GetCoach(a platform.AppRequest) (platform.AppItem, map[string]string, error) {
	return DecodeCoach(a.Personal("coach-profile", "settings"))
}

func DecodeCoach(x platform.AppItem, err error) (platform.AppItem, map[string]string, error) {
	v := map[string]string{}
	if err == nil && x.Version > 0 {
		err = json.Unmarshal(x.Data, &v)
	}
	return x, v, err
}

const CoachModel = "@cf/google/gemma-4-26b-a4b-it"

var CoachSlots = make(chan struct{}, 2)

var CoachHTTP = &http.Client{Timeout: 18 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func CoachCost(input, output int) int { return (input*9091 + output*27273 + 999999) / 1000000 }

func CoachAllowed(total, own, reserve int, background bool) bool {
	if total+reserve > 9500 || own+reserve > 4500 {
		return false
	}
	if background && (total >= 8500 || total >= 7000 && own >= 1200) {
		return false
	}
	return true
}

// Reserve on a separate, short committed transaction before contacting the provider.
// A cancelled HTTP request must not undo a charge already sent upstream.
func ReserveCoach(ctx context.Context, db *sql.DB, member string, amount int, background bool) (string, bool) {
	now := time.Now().UTC()
	if now.Hour() == 23 && now.Minute() == 59 && now.Second() >= 35 {
		return "", false
	}
	day := now.Format(time.DateOnly)
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return "", false
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(6722202)"); e != nil {
		return "", false
	}
	var total, own int
	if e = tx.QueryRowContext(ctx, `SELECT coalesce(sum(neurons),0),coalesce(sum(neurons) FILTER (WHERE member=$2),0) FROM lifeos_inference_budget WHERE utc_day=$1`, day, member).Scan(&total, &own); e != nil || !CoachAllowed(total, own, amount, background) {
		return "", false
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO lifeos_inference_budget(utc_day,member,neurons,requests) VALUES ($1,$2,$3,1) ON CONFLICT(utc_day,member) DO UPDATE SET neurons=lifeos_inference_budget.neurons+excluded.neurons,requests=lifeos_inference_budget.requests+1`, day, member, amount); e != nil {
		return "", false
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM lifeos_inference_budget WHERE utc_day<current_date-31"); e != nil {
		return "", false
	}
	return day, tx.Commit() == nil
}

func ResizeMeal(img image.Image, side float64) image.Image {
	b := img.Bounds()
	scale := max(1.0, float64(max(b.Dx(), b.Dy()))/side)
	w, h := max(1, int(float64(b.Dx())/scale)), max(1, int(float64(b.Dy())/scale))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			dst.Set(x, y, img.At(b.Min.X+x*b.Dx()/w, b.Min.Y+y*b.Dy()/h))
		}
	}
	return dst
}

func smallMeal(img image.Image) string {
	dst := ResizeMeal(img, 700)
	var raw bytes.Buffer
	if jpeg.Encode(&raw, dst, &jpeg.Options{Quality: 75}) != nil || raw.Len() > 512<<10 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(raw.Bytes())
}

func AllowedPhoto(a platform.AppRequest, img image.Image) string {
	if !CoachConfigured() {
		return ""
	}
	// A background briefing can hold this row for the entire provider call.
	// Use the local scanner immediately instead of queuing behind it.
	key, e := platform.AppProof(a.App, a.ID, "personal/coach-profile", "settings")
	if e != nil {
		return ""
	}
	var free bool
	if e = a.Tx.QueryRowContext(a.Ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended($1,127))", platform.Digest(key)).Scan(&free); e != nil || !free {
		return ""
	}
	_, p, e := GetCoach(a)
	if e != nil || p["cloud"] != "yes" || p["photo"] != "yes" {
		return ""
	}
	return smallMeal(img)
}

func InvalidateBriefs(a platform.AppRequest) error {
	_, err := a.Tx.ExecContext(a.Ctx, "DELETE FROM lifeos_item WHERE app IN ('daily','health') AND owner=$1 AND kind IN ('coach-memo','coach-event')", a.ID)
	return err
}
