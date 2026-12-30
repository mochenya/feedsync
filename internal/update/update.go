// Package update installs stable feedsync releases from GitHub.
package update

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const stagePrefix = ".feedsync-update-"
const releases = "https://github.com/mochenya/feedsync/releases"

var stable = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type Result struct {
	Current string `json:"current"`
	Latest  string `json:"latest"`
	Status  string `json:"status"`
}

// Run checks the latest stable release and optionally replaces the running binary.
func Run(ctx context.Context, current string, check bool) (Result, error) {
	return run(ctx, releases, current, check, os.Executable)
}

func run(ctx context.Context, base, current string, check bool, executable func() (string, error)) (Result, error) {
	if !stable.MatchString("v" + current) {
		return Result{}, fmt.Errorf("invalid installed version %q", current)
	}
	client := &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || req.URL.Scheme != via[0].URL.Scheme {
			return fmt.Errorf("unexpected release redirect")
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, base+"/latest", nil)
	if err != nil {
		return Result{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	resp.Body.Close()
	tag, ok := strings.CutPrefix(resp.Request.URL.String(), base+"/tag/")
	if resp.StatusCode != 200 || !ok || !stable.MatchString(tag) {
		return Result{}, fmt.Errorf("no stable release found at %s/latest (%s)", base, resp.Status)
	}
	result := Result{current, tag[1:], "up_to_date"}
	if !newer(result.Latest, current) {
		return result, nil
	}
	result.Status = "available"
	if check {
		return result, nil
	}
	if (runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows") || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		return Result{}, fmt.Errorf("install manually from %s/tag/%s", base, tag)
	}
	path, err := executable()
	if err != nil {
		return Result{}, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return Result{}, err
	}
	name := fmt.Sprintf("feedsync_%s_%s_%s", result.Latest, runtime.GOOS, runtime.GOARCH)
	if err := install(ctx, client, base+"/download/"+tag+"/", name, path); err != nil {
		return Result{}, err
	}
	result.Status = "updated"
	return result, nil
}

// Compare canonical decimal components without integer overflow.
func newer(latest, current string) bool {
	parts := strings.Split(current, ".")
	for i, n := range strings.Split(latest, ".") {
		if len(n) != len(parts[i]) {
			return len(n) > len(parts[i])
		}
		if n != parts[i] {
			return n > parts[i]
		}
	}
	return false
}

func download(ctx context.Context, client *http.Client, url string, out io.Writer, limit int64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: %s", url, resp.Status)
	}
	n, err := io.Copy(out, io.LimitReader(resp.Body, limit+1))
	if n > limit {
		return fmt.Errorf("download too large: %s", url)
	}
	return err
}

func install(ctx context.Context, client *http.Client, base, name, target string) error {
	var manifest bytes.Buffer
	if err := download(ctx, client, base+"checksums.txt", &manifest, 1<<20); err != nil {
		return err
	}
	archive := name + archiveExt
	var digest string
	lines := bufio.NewScanner(&manifest)
	for lines.Scan() {
		f := strings.Fields(lines.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "./") == archive {
			if digest != "" {
				return fmt.Errorf("duplicate checksum for %s", archive)
			}
			digest = f[0]
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}
	if digest == "" {
		return fmt.Errorf("missing checksum for %s", archive)
	}
	dir, err := os.MkdirTemp(filepath.Dir(target), stagePrefix)
	if err != nil {
		return fmt.Errorf("cannot stage update beside %s: %w", target, err)
	}
	// Never recursively delete a backup left by a failed rollback.
	defer os.Remove(dir)
	archivePath := filepath.Join(dir, archive)
	defer os.Remove(archivePath)
	file, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	if err := download(ctx, client, base+archive, io.MultiWriter(file, hash), 128<<20); err != nil {
		return err
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != digest {
		return fmt.Errorf("SHA-256 mismatch for %s", archive)
	}
	if _, err = file.Seek(0, 0); err != nil {
		return err
	}
	staged := filepath.Join(dir, binaryName)
	defer os.Remove(staged)
	if err := extract(file, name+"/"+binaryName, staged); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return replace(staged, target)
}
