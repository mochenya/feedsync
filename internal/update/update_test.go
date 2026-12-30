package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestRelease(t *testing.T) {
	const tag = "v0.10.0"
	name := "feedsync_0.10.0_" + runtime.GOOS + "_" + runtime.GOARCH
	var archive bytes.Buffer
	if runtime.GOOS == "windows" {
		zw := zip.NewWriter(&archive)
		w, err := zw.Create(name + "/feedsync.exe")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("new")); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		name += ".zip"
	} else {
		gz := gzip.NewWriter(&archive)
		tw := tar.NewWriter(gz)
		if err := tw.WriteHeader(&tar.Header{Name: name + "/feedsync", Size: 3, Mode: 0755}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("new")); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		name += ".tar.gz"
	}
	for _, tc := range []struct {
		current      string
		check, bad   bool
		status, want string
	}{
		{"0.9.9", true, false, "available", "old"},
		{"0.10.0", false, false, "up_to_date", "old"},
		{"1.0.0", false, false, "up_to_date", "old"},
		{"0.9.9", false, true, "", "old"},
		{"0.9.9", false, false, "updated", "new"},
	} {
		t.Run(tc.current+"/"+tc.status, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), binaryName)
			if err := os.WriteFile(target, []byte("old"), 0755); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/latest":
					http.Redirect(w, r, "/tag/"+tag, 302)
				case "/tag/" + tag:
				case "/download/" + tag + "/checksums.txt":
					fmt.Fprintf(w, "%x  ./%s\n", sha256.Sum256(archive.Bytes()), name)
				case "/download/" + tag + "/" + name:
					w.Write(archive.Bytes())
					if tc.bad {
						w.Write([]byte("bad"))
					}
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			got, err := run(t.Context(), server.URL, tc.current, tc.check, func() (string, error) {
				if tc.check || tc.status == "up_to_date" {
					t.Error("unexpected install")
				}
				return target, nil
			})
			if (err != nil) != tc.bad || got.Status != tc.status {
				t.Fatalf("result %+v, error %v", got, err)
			}
			data, err := os.ReadFile(target)
			if err != nil || string(data) != tc.want {
				t.Fatalf("file %q, error %v", data, err)
			}
		})
	}
}
