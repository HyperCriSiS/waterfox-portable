package selfupdate

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDownload(t *testing.T) {
	always := func(int64, int64) bool { return true }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/file":
			w.Header().Set("Content-Length", "200000")
			w.Write([]byte(strings.Repeat("x", 200000)))
		case "/late":
			time.Sleep(2 * time.Second)
		case "/stalled":
			w.Write([]byte("start"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var done, total int64
	content, err := Download(server.URL+"/file", 200000, func(d, t int64) bool { done, total = d, t; return true })
	if err != nil || len(content) != 200000 || done != 200000 || total != 200000 {
		t.Fatalf("got %d bytes, progress %d of %d, %v", len(content), done, total, err)
	}
	if _, err := Download(server.URL+"/file", 199999, always); err == nil {
		t.Error("file above the limit accepted")
	}
	if _, err := Download(server.URL+"/missing", 1000, always); err == nil {
		t.Error("missing file accepted")
	}
	if _, err := Download(server.URL+"/file", 200000, func(int64, int64) bool { return false }); !errors.Is(err, ErrCanceled) {
		t.Errorf("cancel returned %v", err)
	}

	// A cancel is noticed before anything arrived.
	started := time.Now()
	if _, err := Download(server.URL+"/late", 1000, func(int64, int64) bool { return false }); !errors.Is(err, ErrCanceled) || time.Since(started) > time.Second {
		t.Errorf("early cancel returned %v after %s", err, time.Since(started))
	}

	stall = 200 * time.Millisecond
	defer func() { stall = 30 * time.Second }()
	started = time.Now()
	if _, err := Download(server.URL+"/stalled", 1000, always); err == nil || errors.Is(err, ErrCanceled) {
		t.Errorf("stalled download returned %v", err)
	}
	if time.Since(started) > 5*time.Second {
		t.Error("stalled download was not ended in time")
	}
}
