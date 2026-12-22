package iconify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Load makes sure the icons of the full names, "prefix:name", are there,
// from disk or downloaded from Iconify's API, and returns an error for
// those that couldn't be: a name not found, or the network down. Icon
// calls it for what it shows; call it to have icons there before a view
// shows them, or to read them with SVG.
func Load(ctx context.Context, names ...string) error {
	var waits []<-chan error
	for _, n := range names {
		waits = append(waits, shared.request(n))
	}
	var errs []error
	for _, w := range waits {
		select {
		case err := <-w:
			errs = append(errs, err)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return errors.Join(errs...)
}

// SetAPI sets the hosts of Iconify's API to ask, in turn, until one
// answers: by default Iconify's own, https://api.iconify.design,
// https://api.simplesvg.com and https://api.unisvg.com. Give one of your
// own where those can't be reached (https://iconify.design/docs/api/hosting.html).
func SetAPI(hosts ...string) {
	shared.mu.Lock()
	defer shared.mu.Unlock()
	shared.hosts = slices.Clone(hosts)
}

// SetClient sets what downloads icons, as one with a proxy.
func SetClient(c *http.Client) {
	shared.mu.Lock()
	defer shared.mu.Unlock()
	shared.client = c
}

// SetCacheDir sets the directory icons downloaded are kept in, across runs:
// by default mygo-iconify in the user's cache directory. "" keeps none.
func SetCacheDir(dir string) {
	shared.mu.Lock()
	defer shared.mu.Unlock()
	shared.dir, shared.dirSet = dir, true
}

const (
	// gather is how long requests wait for others, to ask for a view's
	// icons together.
	gather = 10 * time.Millisecond
	// maxQuery bounds the length of a request's list of names, as
	// Iconify's API does.
	maxQuery = 450
	timeout  = 20 * time.Second
)

type loader struct {
	mu     sync.Mutex
	hosts  []string
	client *http.Client
	dir    string
	dirSet bool
	// waiting are those waiting for each icon, queued or downloading;
	// queued are the names the next flush asks for.
	waiting map[string][]chan error
	queued  []string
	timer   *time.Timer
}

var shared = &loader{
	hosts:   []string{"https://api.iconify.design", "https://api.simplesvg.com", "https://api.unisvg.com"},
	waiting: map[string][]chan error{},
}

// request returns a channel that gets nil once the icon is there, or why
// it isn't.
func (l *loader) request(full string) <-chan error {
	ch := make(chan error, 1)
	if _, ok := Lookup(full); ok {
		ch <- nil
		return ch
	}
	if _, _, ok := split(full); !ok {
		ch <- fmt.Errorf("iconify: %q is no icon name, as prefix:name", full)
		return ch
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	w, coming := l.waiting[full]
	l.waiting[full] = append(w, ch)
	if !coming {
		l.queued = append(l.queued, full)
		if l.timer == nil {
			l.timer = time.AfterFunc(gather, l.flush)
		}
	}
	return ch
}

// flush asks for what's queued, a request a set.
func (l *loader) flush() {
	l.mu.Lock()
	queued := l.queued
	l.queued, l.timer = nil, nil
	l.mu.Unlock()
	sets := map[string][]string{}
	for _, full := range queued {
		prefix, name, _ := split(full)
		sets[prefix] = append(sets[prefix], name)
	}
	for prefix, names := range sets {
		go func() {
			errs := l.bring(prefix, names)
			l.mu.Lock()
			defer l.mu.Unlock()
			for _, n := range names {
				full := prefix + ":" + n
				for _, ch := range l.waiting[full] {
					ch <- errs[n]
				}
				delete(l.waiting, full)
			}
		}()
	}
}

// bring adds a set's icons, from disk or the API, and returns the errors
// of those it couldn't.
func (l *loader) bring(prefix string, names []string) map[string]error {
	errs := map[string]error{}
	dir := l.directory()
	var missing []string
	for _, n := range names {
		if dir != "" {
			if data, err := os.ReadFile(cachePath(dir, prefix, n)); err == nil {
				var d IconData
				if json.Unmarshal(data, &d) == nil && d.Body != "" {
					Add(prefix+":"+n, d)
					continue
				}
			}
		}
		missing = append(missing, n)
	}
	// A request a slice of names short enough for a URL.
	for len(missing) > 0 {
		k, size := 0, 0
		for k < len(missing) && (k == 0 || size+len(missing[k])+1 <= maxQuery) {
			size += len(missing[k]) + 1
			k++
		}
		batch := missing[:k]
		missing = missing[k:]
		c, err := l.fetch(prefix, batch)
		for _, n := range batch {
			full := prefix + ":" + n
			if err != nil {
				errs[n] = err
				continue
			}
			d, ok := c.resolve(n)
			if !ok {
				errs[n] = fmt.Errorf("iconify: no icon %s", full)
				continue
			}
			Add(full, d)
			if dir != "" {
				if data, err := json.Marshal(d); err == nil {
					writeFile(cachePath(dir, prefix, n), data)
				}
			}
		}
	}
	return errs
}

// fetch asks the hosts in turn for some of a set's icons.
func (l *loader) fetch(prefix string, names []string) (*collection, error) {
	l.mu.Lock()
	hosts, client := l.hosts, l.client
	l.mu.Unlock()
	if client == nil {
		client = http.DefaultClient
	}
	if len(hosts) == 0 {
		return nil, errors.New("iconify: no API hosts")
	}
	var errs []error
	for _, host := range hosts {
		u := strings.TrimRight(host, "/") + "/" + url.PathEscape(prefix) + ".json?icons=" + url.QueryEscape(strings.Join(names, ","))
		c, err := get(client, u)
		if err == nil {
			return c, nil
		}
		errs = append(errs, err)
		if _, ok := errors.AsType[notFound](err); ok {
			break // no such set: other hosts have the same sets
		}
	}
	return nil, errors.Join(errs...)
}

// notFound is the answer for a set the API doesn't have.
type notFound struct{ url string }

func (e notFound) Error() string { return "iconify: " + e.url + ": no such icon set" }

func get(client *http.Client, u string) (*collection, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("iconify: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, notFound{u}
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("iconify: %s: %s", u, res.Status)
	}
	var c collection
	if err := json.NewDecoder(io.LimitReader(res.Body, 16<<20)).Decode(&c); err != nil {
		return nil, fmt.Errorf("iconify: %s: %w", u, err)
	}
	return &c, nil
}

func (l *loader) directory() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.dirSet {
		l.dirSet = true
		if cache, err := os.UserCacheDir(); err == nil {
			l.dir = filepath.Join(cache, "mygo-iconify")
		}
	}
	return l.dir
}

// cachePath is where an icon is kept; split checked its names.
func cachePath(dir, prefix, name string) string {
	return filepath.Join(dir, prefix, name+".json")
}

// writeFile writes the whole file or none, as other runs read it.
func writeFile(path string, data []byte) {
	if os.MkdirAll(filepath.Dir(path), 0o755) != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "tmp-")
	if err != nil {
		return
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil || os.Rename(tmp.Name(), path) != nil {
		os.Remove(tmp.Name())
	}
}
