// Package progress draws one self-erasing progress line for work that takes a
// while.
package progress

import (
	"io"
	"strings"
	"sync"
	"time"
)

const (
	// Delay is how long a call runs before its first line, so that a quick
	// call stays silent.
	Delay = 500 * time.Millisecond
	// Interval is the least time between two redraws.
	Interval = 100 * time.Millisecond
)

// Reporter writes the progress of a call to one terminal line. A nil Reporter
// draws nothing. It is safe for concurrent use.
type Reporter struct {
	w      io.Writer
	format func(done, total int64) string
	now    func() time.Time

	mu    sync.Mutex
	start time.Time
	last  time.Time
	width int
}

// New returns a Reporter that draws format(done, total) on w, counting Delay
// from now. A nil w gives a Reporter that draws nothing.
func New(w io.Writer, now func() time.Time, format func(done, total int64) string) *Reporter {
	if w == nil {
		return nil
	}
	return &Reporter{w: w, format: format, now: now, start: now()}
}

// Report shows done of total, once Delay has passed and at most once per
// Interval.
func (r *Reporter) Report(done, total int64) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	t := r.now()
	if t.Sub(r.start) < Delay || r.width > 0 && t.Sub(r.last) < Interval {
		return
	}
	r.last = t
	line := r.format(done, total)
	pad := max(r.width-len(line), 0)
	io.WriteString(r.w, "\r"+line+strings.Repeat(" ", pad))
	r.width = max(r.width, len(line))
}

// Finish erases the line, if one is drawn, and leaves the cursor at the start
// of it. A later Report draws again.
func (r *Reporter) Finish() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.width > 0 {
		io.WriteString(r.w, "\r"+strings.Repeat(" ", r.width)+"\r")
		r.width = 0
	}
}
