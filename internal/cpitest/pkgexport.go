package cpitest

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"slices"
)

// servePackageExport answers IntegrationPackages('<id>')/$value like the
// tenant: a zip with a base64 index (resources.cnt) and one archive per
// artifact without its metainfo.prop, whose description is in the index.
func (m *Tenant) servePackageExport(w http.ResponseWriter, pkg string) {
	if !slices.ContainsFunc(m.Packages, func(p Package) bool { return p.ID == pkg }) {
		notFound(w)
		return
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	resources := []map[string]any{{"id": "pkg0", "uniqueId": pkg, "resourceType": "ContentPackage", "semanticVersion": "1.0.0"}}
	for i, id := range sortedKeys(m.Artifacts) {
		a := m.Artifacts[id]
		if a.Package != pkg || a.Zip == nil {
			continue
		}
		archive, description := splitMetainfo(a.Zip)
		typ := a.Type
		if typ == "Integration" {
			typ = "IFlow"
		}
		rid := fmt.Sprintf("res%d", i)
		r := map[string]any{"id": rid, "uniqueId": id, "name": id + ".zip", "resourceType": typ, "semanticVersion": a.DesignVersion,
			"privilegeState": "EDIT_ALLOWED", "isRestricted": a.Restricted,
			"additionalAttributes": map[string]any{"Description": map[string]any{"attributeValues": []string{description}}}}
		if !a.ModifiedAt.IsZero() {
			r["modifiedAt"] = a.ModifiedAt.UnixMilli()
		}
		resources = append(resources, r)
		f, _ := zw.Create(rid + "_content")
		_, _ = f.Write(archive)
	}
	index, _ := json.Marshal(map[string]any{"resources": resources})
	f, _ := zw.Create("resources.cnt")
	_, _ = io.WriteString(f, base64.StdEncoding.EncodeToString(index))
	_ = zw.Close()
	_, _ = w.Write(out.Bytes())
}

// splitMetainfo returns the archive without metainfo.prop and its plain
// (unescaped, single line) description.
func splitMetainfo(archive []byte) ([]byte, string) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return archive, ""
	}
	meta, err := fs.ReadFile(zr, "metainfo.prop")
	if err != nil {
		return archive, ""
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		if f.Name != "metainfo.prop" {
			_ = zw.Copy(f)
		}
	}
	_ = zw.Close()
	_, description, _ := bytes.Cut(bytes.TrimSpace(meta), []byte("description="))
	return out.Bytes(), string(description)
}
