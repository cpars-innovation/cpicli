package graphfetch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestZZWindowsDebug(t *testing.T) {
	n := 0
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(`{"nodes":[],"edges":[]}`))
	}))
	defer gw.Close()
	for _, cache := range []string{t.TempDir(), ""} {
		f := &Fetcher{Gateway: gw.URL + "/t/dev", CacheDir: cache}
		p, err := f.Path(context.Background(), gw.URL+"/catalog/graph.json")
		t.Logf("cache=%q path=%q err=%v requests=%d", cache, p, err, n)
		meta := p[:len(p)-len(".json")] + ".meta.json"
		data, _, err := readRegular(meta)
		t.Logf("readRegular(meta) err=%v data=%s", err, data)
		_, _, err = readRegular(p)
		t.Logf("readRegular(copy) err=%v", err)
		entries, _ := os.ReadDir(filepath.Dir(p))
		for _, e := range entries {
			t.Logf("  entry %s", e.Name())
		}
		f2 := &Fetcher{Gateway: gw.URL + "/t/dev", CacheDir: cache}
		p2, err := f2.Path(context.Background(), gw.URL+"/catalog/graph.json")
		t.Logf("second: path=%q err=%v requests=%d", p2, err, n)
		s, err := f2.sum(p)
		t.Logf("sum err=%v %s", err, s)
	}
}
