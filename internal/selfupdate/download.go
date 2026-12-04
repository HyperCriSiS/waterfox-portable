package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ErrCanceled ends a download that the user stopped.
var ErrCanceled = errors.New("canceled by the user")

// A connection that delivers nothing for this long ends the download.
var stall = 30 * time.Second

// A file of at least splitFrom bytes is fetched over several connections at
// once, when the server serves parts of a file.
const (
	connections = 3
	splitFrom   = 1 << 20
)

type piece struct {
	offset int64
	data   []byte
	total  int64
	err    error
}

// Download fetches at most limit bytes. A slow connection may take its time,
// only a stalled one ends the download. going is asked several times a
// second whether to go on, also while nothing arrives.
func Download(address string, limit int64, going func(done, total int64) bool) ([]byte, error) {
	content, err := download(address, limit, limit >= splitFrom, going)
	if err != nil && err != ErrCanceled && limit >= splitFrom {
		// What failed in parts may still work in one piece.
		content, err = download(address, limit, false, going)
	}
	return content, err
}

func download(address string, limit int64, split bool, going func(done, total int64) bool) ([]byte, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pieces := make(chan piece)
	go fetch(ctx, address, limit, split, pieces)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	var content []byte
	done, total, last := int64(0), int64(-1), time.Now()
	for finished := false; ; {
		select {
		case p := <-pieces:
			end := p.offset + int64(len(p.data))
			if end > limit {
				return nil, fmt.Errorf("%s: larger than %d bytes", address, limit)
			}
			if end > int64(len(content)) {
				content = append(content, make([]byte, end-int64(len(content)))...)
			}
			copy(content[p.offset:], p.data)
			done, last = done+int64(len(p.data)), time.Now()
			if p.err == nil {
				total = p.total
			} else if finished = p.err == io.EOF; !finished {
				return nil, p.err
			} else if done != int64(len(content)) {
				return nil, fmt.Errorf("%s: incomplete", address)
			}
		case <-tick.C:
			if time.Since(last) > stall {
				return nil, fmt.Errorf("%s: no data for %s", address, stall)
			}
		}
		if !going(done, total) {
			return nil, ErrCanceled
		}
		if finished {
			return content, nil
		}
	}
}

// fetch delivers the file in pieces and ends with io.EOF or the first error.
func fetch(ctx context.Context, address string, limit int64, split bool, pieces chan<- piece) {
	send := func(p piece) bool {
		select {
		case pieces <- p:
			return true
		case <-ctx.Done():
			return false
		}
	}
	size := int64(-1)
	if split {
		size = rangedSize(ctx, address)
		// The answer counts as a sign of life, like every piece.
		if size > limit || !send(piece{total: size}) {
			send(piece{err: fmt.Errorf("%s: larger than %d bytes", address, limit)})
			return
		}
	}
	var parts sync.WaitGroup
	part := func(from, to int64) {
		defer parts.Done()
		if err := fetchPart(ctx, address, from, to, size, send); err != nil {
			send(piece{err: err})
		}
	}
	if size < splitFrom {
		parts.Add(1)
		go part(0, -1)
	} else {
		for i := int64(0); i < connections; i++ {
			parts.Add(1)
			go part(size*i/connections, size*(i+1)/connections-1)
		}
	}
	parts.Wait()
	send(piece{err: io.EOF})
}

// rangedSize returns the size of the file when the server serves parts of
// it, and -1 otherwise.
func rangedSize(ctx context.Context, address string) int64 {
	resp, err := get(ctx, http.DefaultClient, address, 0, 0)
	if err != nil {
		return -1
	}
	resp.Body.Close()
	_, size, found := strings.Cut(resp.Header.Get("Content-Range"), "bytes 0-0/")
	if total, err := strconv.ParseInt(size, 10, 64); resp.StatusCode == http.StatusPartialContent && found && err == nil {
		return total
	}
	return -1
}

// get asks for the bytes from..to of the file, or for all of it when to is
// negative.
func get(ctx context.Context, client *http.Client, address string, from, to int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	if to >= 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
	}
	return client.Do(req)
}

// fetchPart sends the bytes from..to of the file, or all of it when to is
// negative. total is the size of the whole file, when known.
func fetchPart(ctx context.Context, address string, from, to, total int64, send func(piece) bool) error {
	// A transport of its own, or the parts would share one connection.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	defer transport.CloseIdleConnections()
	resp, err := get(ctx, &http.Client{Transport: transport}, address, from, to)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	wanted, sent := http.StatusOK, ""
	if to >= 0 {
		wanted, sent = http.StatusPartialContent, fmt.Sprintf("bytes %d-%d/%d", from, to, total)
	} else {
		total = resp.ContentLength
	}
	if resp.StatusCode != wanted || resp.Header.Get("Content-Range") != sent && to >= 0 {
		return fmt.Errorf("%s: %s %s", address, resp.Status, resp.Header.Get("Content-Range"))
	}
	for offset := from; ; {
		data := make([]byte, 64<<10)
		n, err := resp.Body.Read(data)
		if to >= 0 && offset+int64(n) > to+1 {
			return fmt.Errorf("%s: more than the part asked for", address)
		}
		if n > 0 && !send(piece{offset: offset, data: data[:n], total: total}) {
			return nil
		}
		offset += int64(n)
		if err == io.EOF {
			if to >= 0 && offset != to+1 {
				return io.ErrUnexpectedEOF
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
}
