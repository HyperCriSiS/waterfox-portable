package selfupdate

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestDownloadInParts(t *testing.T) {
	file := make([]byte, 3<<20+7)
	for i := range file {
		file[i] = byte(i * 31 >> 3)
	}
	var mutex sync.Mutex
	var ranges []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mutex.Lock()
		ranges = append(ranges, r.Header.Get("Range"))
		mutex.Unlock()
		switch r.URL.Path {
		case "/parts":
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file))
		case "/whole":
			w.Header().Set("Content-Length", strconv.Itoa(len(file)))
			w.Write(file)
		case "/small":
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file[:1000]))
		case "/moved":
			http.Redirect(w, r, "/parts", http.StatusFound)
		case "/flaky":
			// Serves the middle part badly and everything else well.
			if r.Header.Get("Range") == "bytes=1048578-2097155" {
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file))
		case "/huge":
			w.Header().Set("Content-Range", "bytes 0-0/4611686018427387904")
			w.WriteHeader(http.StatusPartialContent)
			w.Write(file[:1])
		case "/liar":
			// Promises parts and then sends the whole file.
			if r.Header.Get("Range") == "bytes=0-0" {
				http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(file))
			} else {
				w.Write(file)
			}
		}
	}))
	defer server.Close()
	always := func(int64, int64) bool { return true }

	for path, want := range map[string][]string{
		"/parts": {"bytes=0-0", "bytes=0-1048577", "bytes=1048578-2097155", "bytes=2097156-3145734"},
		"/moved": {"bytes=0-0", "bytes=0-0", "bytes=0-1048577", "bytes=0-1048577", "bytes=1048578-2097155", "bytes=1048578-2097155", "bytes=2097156-3145734", "bytes=2097156-3145734"},
		"/whole": {"", "bytes=0-0"},
	} {
		ranges = nil
		var done, total int64
		content, err := Download(server.URL+path, 64<<20, func(d, t int64) bool { done, total = d, t; return true })
		if err != nil || !bytes.Equal(content, file) || done != int64(len(file)) || total != int64(len(file)) {
			t.Errorf("%s: %d bytes, progress %d of %d, %v", path, len(content), done, total, err)
		}
		got := map[string]int{}
		for _, asked := range ranges {
			got[asked]++
		}
		for _, asked := range want {
			got[asked]--
		}
		for asked, count := range got {
			if count != 0 {
				t.Errorf("%s: unexpected requests %q: %v", path, asked, ranges)
			}
		}
	}

	if content, err := Download(server.URL+"/small", 64<<20, always); err != nil || !bytes.Equal(content, file[:1000]) {
		t.Errorf("small file: %d bytes, %v", len(content), err)
	}
	if _, err := Download(server.URL+"/parts", 2<<20, always); err == nil {
		t.Error("file above the limit accepted")
	}
	// What fails in parts is fetched again in one piece.
	for _, path := range []string{"/flaky", "/liar"} {
		if content, err := Download(server.URL+path, 64<<20, always); err != nil || !bytes.Equal(content, file) {
			t.Errorf("%s: %d bytes, %v", path, len(content), err)
		}
	}
	ranges = nil
	if _, err := Download(server.URL+"/huge", 64<<20, always); err == nil {
		t.Error("file of an absurd size accepted")
	}
	ranges = nil
	if _, err := Download(server.URL+"/parts", 2<<20, always); err == nil || len(ranges) != 2 {
		t.Errorf("file above the limit: %v after requests %q", err, ranges)
	}
}
