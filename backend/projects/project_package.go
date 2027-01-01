package projects

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"hash/crc32"
	"lifeos/backend/internal/platform"
	projectsmodel "lifeos/backend/projects/model"
)

func ProjectExport(p ProjectRecord) (platform.Fields, error) {
	data := projectsmodel.ProjectBundle{Title: p.Title, Goal: p.Goal, Tasks: projectsmodel.ProjectStructure(p.Tasks)}
	raw, e := json.Marshal(platform.Fields{"format": "lifeos", "format_version": "2.0", "schema": "lifeos.records/1", "package_id": "projects-" + p.X.ID, "destination": platform.Fields{"app": "projects", "module": "structure"}, "revision": p.X.Version, "records": []platform.Fields{{"id": p.X.ID, "data": data}}})
	if e != nil {
		return nil, e
	}
	if len(raw) > 512<<10 {
		return nil, platform.Bad("Select a project with a smaller structure")
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	n := uint64(len(raw))
	f, e := z.CreateRaw(&zip.FileHeader{Name: "manifest.json", Method: zip.Store, CRC32: crc32.ChecksumIEEE(raw), CompressedSize64: n, UncompressedSize64: n})
	if e != nil {
		return nil, e
	}
	if _, e = f.Write(raw); e != nil {
		return nil, e
	}
	if e = z.Close(); e != nil {
		return nil, e
	}
	return platform.Fields{"archive": buf.Bytes()}, nil
}
