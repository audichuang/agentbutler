package release

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/audichuang/agentbutler/go/internal/testhome"
)

func TestMain(m *testing.M) { testhome.Main(m) }

const path = "/o/r/releases/download/v1/file"

var file = bytes.Repeat([]byte("release "), 50_000)

// github serves github.com and its API, on two addresses.
func github(t *testing.T, site, rest http.HandlerFunc) {
	t.Helper()
	a, b := httptest.NewServer(site), httptest.NewServer(rest)
	wasWeb, wasAPI, wasWaits, wasStall := web, api, waits, stall
	web, api, waits = a.URL, b.URL, []time.Duration{0, 0, 0}
	t.Cleanup(func() {
		a.Close()
		b.Close()
		web, api, waits, stall = wasWeb, wasAPI, wasWaits, wasStall
	})
}

func fetch(ctx context.Context) ([]byte, []int, error) {
	var out bytes.Buffer
	var percents []int
	err := Download(ctx, Client(nil), web+path, &out, 1<<20, func(p int) { percents = append(percents, p) })
	return out.Bytes(), percents, err
}

func unasked(t *testing.T) http.HandlerFunc {
	return func(_ http.ResponseWriter, r *http.Request) { t.Errorf("the API was asked: %s", r.URL) }
}

func TestADownloadCutOffGoesOn(t *testing.T) {
	for _, ranges := range []bool{true, false} {
		var asked []string
		github(t, func(w http.ResponseWriter, r *http.Request) {
			asked = append(asked, r.Header.Get("Range"))
			var from int
			if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-", &from); err == nil && ranges {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(file)-1, len(file)))
				w.Header().Set("Content-Length", fmt.Sprint(len(file)-from))
				w.WriteHeader(http.StatusPartialContent)
			} else {
				from = 0
				w.Header().Set("Content-Length", fmt.Sprint(len(file)))
			}
			_, _ = w.Write(file[from:min(len(file), len(asked)*150_000)]) // cut short, twice
		}, unasked(t))
		got, percents, err := fetch(t.Context())
		if err != nil || !bytes.Equal(got, file) {
			t.Errorf("ranges %t: %d bytes, %v", ranges, len(got), err)
		}
		if fmt.Sprint(asked) != "[ bytes=150000- bytes=300000-]" {
			t.Errorf("ranges %t: asked for %q", ranges, asked)
		}
		if percents[len(percents)-1] != 100 || percents[len(percents)-1] < percents[0] {
			t.Errorf("progress %v", percents)
		}
	}
}

// answers of the API for the one release.
func theAPI(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o/r/releases/latest", "/repos/o/r/releases/tags/v1":
			fmt.Fprintf(w, `{"tag_name":"v1","assets":[{"name":"other","url":"%[1]s/x"},{"name":"file","url":"%[1]s/assets/7"}]}`, api)
		case "/assets/7":
			if r.Header.Get("Accept") != "application/octet-stream" {
				t.Error("the API was not asked for the file itself")
			}
			_, _ = w.Write(file)
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	}
}

func TestGitHubBlockedGoesByTheAPI(t *testing.T) {
	github(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }, theAPI(t))
	if got, _, err := fetch(t.Context()); err != nil || !bytes.Equal(got, file) {
		t.Errorf("%d bytes, %v", len(got), err)
	}
	if tag, err := Latest(t.Context(), Client(nil), web+"/o/r/releases"); err != nil || tag != "v1" {
		t.Errorf("%q %v", tag, err)
	}
	var out bytes.Buffer
	if err := Download(t.Context(), Client(nil), web+"/o/r/releases/latest/download/file", &out, 1<<20, nil); err != nil || !bytes.Equal(out.Bytes(), file) {
		t.Errorf("the newest release's file: %d bytes, %v", out.Len(), err)
	}
}

func TestDownloadGivesUp(t *testing.T) {
	asked := 0
	status := http.StatusNotFound
	site := func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.WriteHeader(status)
	}
	github(t, site, unasked(t))
	if _, _, err := fetch(t.Context()); err == nil || !strings.Contains(err.Error(), "404") || asked != 1 {
		t.Errorf("a file that is not there: %v, asked %d times", err, asked)
	}
	status = http.StatusForbidden
	github(t, site, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	if _, _, err := fetch(t.Context()); err == nil || !strings.Contains(err.Error(), web+path+": 403") || !strings.Contains(err.Error(), "429") {
		t.Errorf("both refuse: %v", err)
	}
	github(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 2<<20)) }, unasked(t))
	if _, _, err := fetch(t.Context()); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("a file without end: %v", err)
	}
}

func TestADownloadThatStops(t *testing.T) {
	github(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "7")
		if r.Header.Get("Range") == "" {
			_, _ = w.Write([]byte("rel"))
		}
		_ = http.NewResponseController(w).Flush()
		<-r.Context().Done()
	}, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) })
	stall = 100 * time.Millisecond
	if _, _, err := fetch(t.Context()); err == nil || !strings.Contains(err.Error(), "stopped answering") {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := fetch(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

// A server that speaks both gets HTTP/1.1, also after the shared transport, which
// Client copies, was used.
func TestOnlyHTTP1(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.Proto) }))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	_, _ = http.Get(server.URL)
	c := transport()
	if c.TLSClientConfig != nil {
		t.Fatal("it offers what the shared transport does")
	}
	c.TLSClientConfig = &tls.Config{RootCAs: server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs}
	res, err := (&http.Client{Transport: c}).Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Proto != "HTTP/1.1" {
		t.Error(res.Proto)
	}
}
