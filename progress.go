package main

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/go-ole/go-ole"
)

// progress is the progress window of the Windows shell (IProgressDialog). All
// calls come from one thread. Without a window, for example when it cannot be
// created, every method still works and nothing is ever canceled.
type progress struct {
	dialog  *ole.IUnknown
	com     bool
	started time.Time
	drawn   time.Time
}

// Methods of IProgressDialog by their position in the interface.
const (
	progressStart    = 3
	progressStop     = 4
	progressTitle    = 5
	progressCanceled = 7
	progressSet      = 8
	progressLine     = 10

	// The window estimates the remaining time itself and cannot be minimized.
	progressFlags = 0x02 | 0x08
)

func (p *progress) call(method int, args ...uintptr) uintptr {
	if p.dialog == nil {
		return 0
	}
	methods := (*[progressLine + 1]uintptr)(unsafe.Pointer(p.dialog.RawVTable))
	result, _, _ := syscall.SyscallN(methods[method], append([]uintptr{uintptr(unsafe.Pointer(p.dialog))}, args...)...)
	return result
}

func (p *progress) line(number uintptr, text string) {
	pointer, _ := syscall.UTF16PtrFromString(text)
	p.call(progressLine, number, uintptr(unsafe.Pointer(pointer)), 0, 0)
	runtime.KeepAlive(pointer)
}

func showProgress(title, text string) *progress {
	p := &progress{started: time.Now()}
	err := ole.CoInitializeEx(0, ole.COINIT_MULTITHREADED)
	var code *ole.OleError
	// 1 means this thread already uses COM, which still has to be balanced.
	p.com = err == nil || errors.As(err, &code) && code.Code() == 1
	p.dialog, _ = ole.CreateInstance(ole.NewGUID("{F8383852-FCD3-11D1-A6B9-006097DF5BD4}"), ole.NewGUID("{EBBC7C04-315E-11D2-B62F-006097DF5BD4}"))
	pointer, _ := syscall.UTF16PtrFromString(title)
	p.call(progressTitle, uintptr(unsafe.Pointer(pointer)))
	runtime.KeepAlive(pointer)
	p.line(1, text)
	p.call(progressStart, 0, 0, progressFlags, 0)
	return p
}

// update shows how far the download is and reports whether to go on.
func (p *progress) update(done, total int64) bool {
	if time.Since(p.drawn) > 200*time.Millisecond {
		p.drawn = time.Now()
		const mb = 1 << 20
		speed := float64(done) / mb / time.Since(p.started).Seconds()
		if total > 0 {
			p.line(2, fmt.Sprintf("%.1f of %.1f MB, %.1f MB/s", float64(done)/mb, float64(total)/mb, speed))
			p.call(progressSet, uintptr(done), uintptr(total))
		} else {
			p.line(2, fmt.Sprintf("%.1f MB, %.1f MB/s", float64(done)/mb, speed))
		}
	}
	return !p.canceled()
}

// canceled reports whether the user pressed the cancel button.
func (p *progress) canceled() bool {
	return uint32(p.call(progressCanceled)) != 0
}

func (p *progress) close() {
	p.call(progressStop)
	if p.dialog != nil {
		p.dialog.Release()
	}
	if p.com {
		ole.CoUninitialize()
	}
}
