package updates

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"lifeos/backend/internal/platform"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// The index covers the exact signed APK. Content-defined boundaries resync
// after insertions, so an Android client can reuse any installed version.
// The same deterministic splitter is implemented in ApkBlocks.kt.
const (
	apkMinBlock = 16 << 10
	apkMaxBlock = 256 << 10
	apkLimit    = 200 << 20
)

type apkIndex struct {
	file   os.FileInfo
	sum    string
	wire   []byte
	blocks []apkPart
}

type apkPart struct{ offset, size int64 }

var activeAPK struct {
	sync.Mutex
	index *apkIndex
}

var apkGear = func() (table [256]uint32) {
	x := uint32(0x67452301)
	for i := range table {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		table[i] = x
	}
	return
}()

func indexAPK(f *os.File, info os.FileInfo) (*apkIndex, error) {
	activeAPK.Lock()
	defer activeAPK.Unlock()
	if v := activeAPK.index; v != nil && os.SameFile(info, v.file) && info.ModTime() == v.file.ModTime() && info.Size() == v.file.Size() {
		return v, nil
	}
	if !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > apkLimit {
		return nil, os.ErrInvalid
	}
	index := &apkIndex{file: info, wire: make([]byte, 44)}
	digest := sha256.New()
	buf := make([]byte, apkMaxBlock)
	at, used := int64(0), 0
	for at < info.Size() {
		want := min(int64(len(buf)), info.Size()-at)
		if _, err := io.ReadFull(f, buf[used:want]); err != nil {
			return nil, err
		}
		n := min(int(want), apkMinBlock)
		var rolling uint32
		for n < int(want) {
			rolling = (rolling << 1) + apkGear[buf[n]]
			n++
			if rolling&0xffff == 0 {
				break
			}
		}
		digest.Write(buf[:n])
		hash := sha256.Sum256(buf[:n])
		index.wire = binary.BigEndian.AppendUint32(index.wire, uint32(n))
		index.wire = append(index.wire, hash[:]...)
		index.blocks = append(index.blocks, apkPart{at, int64(n)})
		at += int64(n)
		used = copy(buf, buf[n:want])
	}
	copy(index.wire, "LADB0001")
	sum := digest.Sum(nil)
	copy(index.wire[8:], sum)
	binary.BigEndian.PutUint32(index.wire[40:], uint32(len(index.blocks)))
	index.sum = hex.EncodeToString(sum)
	activeAPK.index = index
	return index, nil
}

// Serve requested blocks as ONE resumable byte stream, with no per-device
// patch artifacts on disk. A bitmap can select each public APK block once.
type apkStream struct {
	file  io.ReaderAt
	parts []apkPart
	ends  []int64
}

func (stream apkStream) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, os.ErrInvalid
	}
	n := 0
	for i := sort.Search(len(stream.ends), func(i int) bool { return stream.ends[i] > off }); i < len(stream.ends) && n < len(p); i++ {
		block := stream.parts[i]
		left := stream.ends[i] - off
		copied, err := stream.file.ReadAt(p[n:n+min(int(left), len(p)-n)], block.offset+block.size-left)
		n += copied
		off += int64(copied)
		if err != nil {
			return n, err
		}
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func AndroidBlocks(s *platform.Server, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	hash := q.Get("blocks")
	if len(hash) != 64 || len(q.Get("need")) > 2200 {
		http.Error(w, "Invalid APK request", 400)
		return
	}
	if _, err := hex.DecodeString(hash); err != nil {
		http.Error(w, "Invalid APK digest", 400)
		return
	}
	f, err := os.Open(filepath.Join(s.Releases, "app.apk"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	index, err := indexAPK(f, info)
	if err != nil || hash != index.sum {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store, no-transform")
	w.Header().Set("Content-Type", "application/octet-stream")
	out := &ReleaseWriter{ResponseWriter: w}
	if !q.Has("need") {
		http.ServeContent(out, r, "index", time.Time{}, bytes.NewReader(index.wire))
		return
	}
	bits, err := base64.RawURLEncoding.Strict().DecodeString(q.Get("need"))
	count := len(index.blocks)
	if err != nil || len(bits) != (count+7)/8 || (count%8 != 0 && bits[len(bits)-1]>>(count%8) != 0) {
		http.Error(w, "Invalid block set", 400)
		return
	}
	stream := apkStream{file: f}
	var total int64
	for i, block := range index.blocks {
		if bits[i/8]&(1<<(i%8)) != 0 {
			stream.parts = append(stream.parts, block)
			total += block.size
			stream.ends = append(stream.ends, total)
		}
	}
	if total == 0 {
		http.Error(w, "Empty block set", 400)
		return
	}
	http.ServeContent(out, r, "delta", time.Time{}, io.NewSectionReader(stream, 0, total))
}

// Architecture-specific APKs are optional exports for fresh installations.
// Background updaters always reconstruct and check the universal signed APK.
func AndroidABI(s *platform.Server, w http.ResponseWriter, r *http.Request) {
	abi := r.URL.Query().Get("abi")
	switch abi {
	case "arm64-v8a", "armeabi-v7a", "x86_64":
	default:
		http.NotFound(w, r)
		return
	}
	release, err := os.Open(filepath.Join(s.Releases, "release.json"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer release.Close()
	var m struct {
		Architectures map[string]struct {
			SHA256    string
			SizeBytes int64
			URL       string
		}
	}
	if json.NewDecoder(io.LimitReader(release, 64<<10)).Decode(&m) != nil {
		http.NotFound(w, r)
		return
	}
	asset := m.Architectures[abi]
	if _, err = hex.DecodeString(asset.SHA256); err != nil || len(asset.SHA256) != 64 || asset.SizeBytes <= 0 || asset.SizeBytes > apkLimit || asset.URL != "/api/app.apk?abi="+abi {
		http.NotFound(w, r)
		return
	}
	file, err := os.Open(filepath.Join(s.Releases, abi+".apk"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != asset.SizeBytes {
		http.NotFound(w, r)
		return
	}
	name := "LifeOS-" + abi + ".apk"
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Cache-Control", "private, no-store, no-transform")
	w.Header().Set("ETag", `"`+asset.SHA256+`"`)
	http.ServeContent(&ReleaseWriter{ResponseWriter: w}, r, name, info.ModTime(), file)
}
