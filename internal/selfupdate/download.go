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

// Download fetches at most limit bytes. A slow connection may take its time,
// only a stalled one ends the download. going is asked after every piece
// whether to go on.
func Download(address string, limit int64, going func(done, total int64) bool) ([]byte, error) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stalled := time.AfterFunc(stall, cancel)
	defer stalled.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", address, resp.Status)
	}
	var content []byte
	piece := make([]byte, 64<<10)
	for {
		n, err := resp.Body.Read(piece)
		content = append(content, piece[:n]...)
		stalled.Reset(stall)
		if int64(len(content)) > limit {
			return nil, fmt.Errorf("%s: larger than %d bytes", address, limit)
		}
		if !going(int64(len(content)), resp.ContentLength) {
			return nil, ErrCanceled
		}
		if err == io.EOF {
			return content, nil
		}
		if err != nil {
			return nil, err
		}
	}
}
