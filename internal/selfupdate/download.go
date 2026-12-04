package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ErrCanceled ends a download that the user stopped.
var ErrCanceled = errors.New("canceled by the user")

// A connection that delivers nothing for this long ends the download.
var stall = 30 * time.Second

type piece struct {
	data  []byte
	total int64
	err   error
}

// Download fetches at most limit bytes. A slow connection may take its time,
// only a stalled one ends the download. going is asked several times a
// second whether to go on, also while nothing arrives.
func Download(address string, limit int64, going func(done, total int64) bool) ([]byte, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pieces := make(chan piece)
	go fetch(ctx, address, pieces)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	var content []byte
	total, last := int64(-1), time.Now()
	for finished := false; ; {
		select {
		case p := <-pieces:
			content, total, last = append(content, p.data...), p.total, time.Now()
			if int64(len(content)) > limit {
				return nil, fmt.Errorf("%s: larger than %d bytes", address, limit)
			}
			if finished = p.err == io.EOF; p.err != nil && !finished {
				return nil, p.err
			}
		case <-tick.C:
			if time.Since(last) > stall {
				return nil, fmt.Errorf("%s: no data for %s", address, stall)
			}
		}
		if !going(int64(len(content)), total) {
			return nil, ErrCanceled
		}
		if finished {
			return content, nil
		}
	}
}

// fetch reads the address piece by piece until the end, an error or the
// cancellation of ctx.
func fetch(ctx context.Context, address string, pieces chan<- piece) {
	send := func(p piece) bool {
		select {
		case pieces <- p:
			return p.err == nil
		case <-ctx.Done():
			return false
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		send(piece{err: err})
		return
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		send(piece{err: err})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		send(piece{err: fmt.Errorf("%s: %s", address, resp.Status)})
		return
	}
	for {
		data := make([]byte, 64<<10)
		n, err := resp.Body.Read(data)
		if !send(piece{data[:n], resp.ContentLength, err}) {
			return
		}
	}
}
