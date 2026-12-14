// Package images loads pictures of the music services (covers, artist
// photos, playlist images) once and keeps them on disk, so the browser gets
// them from this server instead of from the services.
package images

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sync/singleflight"
)

// MaxSize is the largest picture accepted.
const MaxSize = 10 << 20

// ErrNotImage is returned for an answer that is no picture.
var ErrNotImage = errors.New("not an image")

// ErrBlockedAddress is returned for addresses outside the public internet.
var ErrBlockedAddress = errors.New("address not allowed")

// Cache keeps pictures under Dir.
type Cache struct {
	Dir  string
	HTTP *http.Client

	group     singleflight.Group
	pruneMu   sync.Mutex
	lastPrune time.Time
}

// New creates a cache in dir. Its HTTP client only connects to public
// addresses (no loopback, private or link-local networks).
func New(dir string) *Cache {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: publicOnly}
	tr := &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second, MaxIdleConnsPerHost: 4}
	return &Cache{Dir: dir, HTTP: &http.Client{Transport: tr, Timeout: 30 * time.Second}}
}

func publicOnly(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsUnspecified() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return fmt.Errorf("%w: %s", ErrBlockedAddress, host)
	}
	return nil
}

// Valid reports whether u is an https picture address the cache loads.
func Valid(u string) bool {
	p, err := url.Parse(u)
	return err == nil && p.Scheme == "https" && p.Host != "" && p.User == nil && len(u) <= 2048
}

// Get returns the file of a picture, loading it on first use.
func (c *Cache) Get(ctx context.Context, u string) (string, error) {
	if !Valid(u) {
		return "", fmt.Errorf("%w: %q", ErrBlockedAddress, u)
	}
	sum := sha256.Sum256([]byte(u))
	key := hex.EncodeToString(sum[:])
	path := filepath.Join(c.Dir, key[:2], key)
	if st, err := os.Stat(path); err == nil && st.Size() > 0 {
		return path, nil
	}
	// one download per picture, also when many rows ask at once
	_, err, _ := c.group.Do(key, func() (any, error) {
		return nil, c.load(context.WithoutCancel(ctx), u, path)
	})
	c.prune()
	return path, err
}

func (c *Cache) load(ctx context.Context, u, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0")
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/jpeg,*/*;q=0.5")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("image: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxSize+1))
	if err != nil {
		return err
	}
	if len(data) > MaxSize {
		return fmt.Errorf("image: larger than %d bytes", MaxSize)
	}
	if !strings.HasPrefix(http.DetectContentType(data), "image/") {
		return ErrNotImage
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".part"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ContentType returns the type of a cached file.
func ContentType(f io.ReadSeeker) string {
	head := make([]byte, 512)
	n, _ := io.ReadFull(f, head)
	_, _ = f.Seek(0, io.SeekStart)
	return http.DetectContentType(bytes.Clone(head[:n]))
}

// MaxAge is how long an unused picture is kept.
const MaxAge = 30 * 24 * time.Hour

// prune removes pictures not used for MaxAge, at most once a day.
func (c *Cache) prune() {
	c.pruneMu.Lock()
	if time.Since(c.lastPrune) < 24*time.Hour {
		c.pruneMu.Unlock()
		return
	}
	c.lastPrune = time.Now()
	c.pruneMu.Unlock()
	go func() {
		limit := time.Now().Add(-MaxAge)
		_ = filepath.WalkDir(c.Dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, err := d.Info(); err == nil && info.ModTime().Before(limit) {
				_ = os.Remove(p)
			}
			return nil
		})
	}()
}

// Touch marks a picture as used (it is kept MaxAge from now).
func Touch(path string) {
	now := time.Now()
	if st, err := os.Stat(path); err == nil && now.Sub(st.ModTime()) > 24*time.Hour {
		_ = os.Chtimes(path, now, now)
	}
}
