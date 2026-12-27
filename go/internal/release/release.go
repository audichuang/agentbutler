// Package release downloads the files of a GitHub release, for the CLI's
// self-update and the desktop app's updater, through what company networks do to
// a download: a proxy, one that cuts it off, one that lets only a part of GitHub
// pass.
package release

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/audichuang/agentbutler/go/internal/git"
)

// Variables for the tests.
var (
	web = "https://github.com"
	api = "https://api.github.com"

	// stall is how long a transfer may stand still.
	stall = time.Minute
	// waits are the pauses before each further try.
	waits = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}
)

func transport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableCompression = true // the body is an archive, whatever a host labels it
	// Some proxies cut large files sent over HTTP/2. A default transport that was
	// used has set its TLS up to offer that.
	t.TLSClientConfig = nil
	t.Protocols = new(http.Protocols)
	t.Protocols.SetHTTP1(true)
	return t
}

// Client gets through company proxies. system is the proxy of the system's settings,
// nil for the CLI's own way to read them.
func Client(system func(*url.URL) *url.URL) *http.Client {
	t := transport()
	through := git.ThroughProxy(t)
	if system != nil {
		t.Proxy = func(req *http.Request) (*url.URL, error) {
			return git.EnvironmentOr(req, func(target *url.URL) (*url.URL, error) { return system(target), nil })
		}
	}
	return &http.Client{Transport: through, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		return secure(req.URL)
	}}
}

// secure refuses plain HTTP.
func secure(u *url.URL) error {
	if u.Scheme == "https" || u.Scheme == "http" && u.Hostname() == "127.0.0.1" {
		return nil
	}
	return final{fmt.Errorf("%s: not an https address", u)}
}

func request(ctx context.Context, method, address string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, nil)
	if err == nil {
		req.Header.Set("User-Agent", "aghub") // GitHub's API refuses without one, and WinHTTP sends none
	}
	return req, err
}

// final is a failure that another try would only repeat.
type final struct{ error }

func (e final) Unwrap() error { return e.error }

// Download writes the file at address to w. One cut off goes on where it stopped;
// one of github.com that sends nothing is tried by GitHub's API, and back.
// percent, when not nil, is told the progress, -1 while the size is unknown. The
// caller checks the content: a signature or a checksum.
func Download(ctx context.Context, c *http.Client, address string, w io.Writer, limit int64, percent func(int)) error {
	d := download{c: c, w: w, limit: limit, percent: percent, last: -1}
	viaAPI := false
	var first, refusal error
	for try := 0; ; try++ {
		before := d.done
		var err error
		if viaAPI {
			var asset string
			if asset, err = assetOf(ctx, c, address); err == nil {
				err = d.get(ctx, asset)
			}
		} else {
			err = d.get(ctx, address)
		}
		if err == nil {
			return nil
		}
		if viaAPI && d.done == before {
			refusal = err
		} else {
			first = err
		}
		if errors.As(err, new(final)) || ctx.Err() != nil || try == len(waits) {
			return byBoth(first, refusal)
		}
		if d.done == before && strings.HasPrefix(address, web+"/") {
			viaAPI = !viaAPI
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(waits[try]):
		}
	}
}

// byBoth is what github.com said, and what its API did when that was asked too.
func byBoth(err, refusal error) error {
	if refusal == nil {
		return err
	}
	return fmt.Errorf("%w (and by GitHub's API: %v)", err, refusal)
}

type download struct {
	c           *http.Client
	w           io.Writer
	done, limit int64
	percent     func(int)
	last        int
}

func (d *download) get(ctx context.Context, address string) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(stall, func() { cancel(errors.New("the server stopped answering")) })
	defer idle.Stop()
	req, err := request(ctx, http.MethodGet, address)
	if err != nil {
		return final{err}
	}
	if err := secure(req.URL); err != nil {
		return err
	}
	if strings.HasPrefix(address, api+"/") {
		req.Header.Set("Accept", "application/octet-stream") // else it describes the file
	}
	if d.done > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", d.done))
	}
	res, err := d.c.Do(req)
	if err != nil {
		return cmp.Or(context.Cause(ctx), err)
	}
	defer res.Body.Close()
	size := res.ContentLength
	switch {
	case res.StatusCode == http.StatusOK:
		// A server that ignores the range sends all of it again.
		if _, err := io.CopyN(io.Discard, res.Body, d.done); err != nil {
			return fmt.Errorf("download interrupted: %w", cmp.Or(context.Cause(ctx), err))
		}
	case res.StatusCode == http.StatusPartialContent && strings.HasPrefix(res.Header.Get("Content-Range"), fmt.Sprintf("bytes %d-", d.done)):
		if size > 0 {
			size += d.done
		}
	case res.StatusCode == http.StatusNotFound:
		return final{fmt.Errorf("%s: %s", address, res.Status)}
	default:
		return fmt.Errorf("%s: %s", address, res.Status)
	}
	if d.percent != nil && size <= 0 {
		d.percent(-1)
	}
	buffer := make([]byte, 64<<10)
	for {
		n, readErr := res.Body.Read(buffer)
		idle.Reset(stall)
		if d.done+int64(n) > d.limit {
			return final{fmt.Errorf("%s: larger than %d bytes", address, d.limit)}
		}
		if _, err := d.w.Write(buffer[:n]); err != nil {
			return final{err}
		}
		d.done += int64(n)
		if now := int(d.done * 100 / max(size, 1)); d.percent != nil && size > 0 && now != d.last {
			d.last = now
			d.percent(now)
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil { // a body shorter than announced included
			return fmt.Errorf("download interrupted: %w", cmp.Or(context.Cause(ctx), readErr))
		}
	}
}

type described struct {
	Tag    string `json:"tag_name"`
	Assets []struct{ Name, URL string }
}

// describe asks the API about a release of github.com/<repository>: "latest" or
// "tags/<tag>".
func describe(ctx context.Context, c *http.Client, repository, which string) (out described, err error) {
	ctx, cancel := context.WithTimeout(ctx, stall)
	defer cancel()
	req, err := request(ctx, http.MethodGet, api+"/repos/"+repository+"/releases/"+which)
	if err != nil {
		return out, err
	}
	res, err := c.Do(req)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return out, fmt.Errorf("%s: %s", req.URL, res.Status)
	}
	return out, json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&out)
}

// assetOf is the API's address of the release file at address.
func assetOf(ctx context.Context, c *http.Client, address string) (string, error) {
	// <owner>/<repo>/releases/download/<tag>/<file>, or …/latest/download/<file>
	p := strings.Split(strings.TrimPrefix(address, web+"/"), "/")
	if len(p) != 6 || p[2] != "releases" {
		return "", final{fmt.Errorf("%s: not a file of a release", address)}
	}
	which := "tags/" + p[4]
	if p[3] == "latest" {
		which = "latest"
	}
	r, err := describe(ctx, c, p[0]+"/"+p[1], which)
	if err != nil {
		return "", err
	}
	for _, a := range r.Assets {
		if a.Name == p[5] && strings.HasPrefix(a.URL, api+"/") {
			return a.URL, nil
		}
	}
	return "", fmt.Errorf("GitHub's API lists no %s in %s", p[5], r.Tag)
}

// Latest is the tag of the newest release at releases, a repository's page of
// them. Its redirect comes first: the API allows few requests without a token.
func Latest(ctx context.Context, c *http.Client, releases string) (string, error) {
	page := releases + "/latest"
	ctx, cancel := context.WithTimeout(ctx, stall)
	defer cancel()
	still := *c
	still.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := request(ctx, http.MethodHead, page)
	if err != nil {
		return "", err
	}
	res, err := still.Do(req)
	if err == nil {
		res.Body.Close()
		if _, tag, ok := strings.Cut(res.Header.Get("Location"), "/releases/tag/"); ok {
			return tag, nil
		}
		err = fmt.Errorf("%s names no release (HTTP %s)", page, res.Status)
	}
	if repository, ok := strings.CutPrefix(strings.TrimSuffix(releases, "/releases"), web+"/"); ok {
		r, refusal := describe(ctx, c, repository, "latest")
		if refusal == nil && r.Tag != "" {
			return r.Tag, nil
		}
		err = byBoth(err, refusal)
	}
	return "", err
}
