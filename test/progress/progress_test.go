package progress_test

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/scoutbin/explore/internal/progress"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func line(done, total int64) string { return fmt.Sprintf("%d/%d", done, total) }

func TestReporterDrawing(t *testing.T) {
	type step struct {
		advance time.Duration
		done    int64
		// finish ends the line instead of reporting.
		finish bool
		// want is what the step adds to the output.
		want string
	}
	erase := func(width int) string { return "\r" + strings.Repeat(" ", width) + "\r" }
	testcases := []struct {
		name  string
		steps []step
	}{
		{"a call under the delay is silent", []step{
			{progress.Delay - 1, 5, false, ""},
			{0, 6, false, ""},
			{0, 0, true, ""},
		}},
		{"the first line comes after the delay", []step{
			{progress.Delay, 5, false, "\r5/10"},
		}},
		{"redraws are at least an interval apart", []step{
			{progress.Delay, 1, false, "\r1/10"},
			{progress.Interval - 1, 2, false, ""},
			{1, 3, false, "\r3/10"},
			{progress.Interval, 4, false, "\r4/10"},
		}},
		{"a shorter line covers the longer one before it", []step{
			{progress.Delay, 100, false, "\r100/10"},
			{progress.Interval, 5, false, "\r5/10  "},
			{0, 0, true, erase(6)},
		}},
		{"finish erases the line and leaves nothing to erase twice", []step{
			{progress.Delay, 1, false, "\r1/10"},
			{0, 0, true, erase(4)},
			{0, 0, true, ""},
		}},
		{"a line can be drawn again after finish", []step{
			{progress.Delay, 1, false, "\r1/10"},
			{0, 0, true, erase(4)},
			{0, 2, false, "\r2/10"},
		}},
	}
	for _, tc := range testcases {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			c := &clock{time.Unix(1000, 0)}
			r := progress.New(&out, c.now, func(done, total int64) string { return line(done, total) })
			for i, s := range tc.steps {
				c.t = c.t.Add(s.advance)
				before := out.Len()
				if s.finish {
					r.Finish()
				} else {
					r.Report(s.done, 10)
				}
				if got := out.String()[before:]; got != s.want {
					t.Errorf("step %d wrote %q, want %q", i, got, s.want)
				}
			}
		})
	}
}

func TestReporterWithoutAWriterIsNilAndSafe(t *testing.T) {
	r := progress.New(nil, time.Now, line)
	if r != nil {
		t.Fatalf("New(nil) = %v, want nil", r)
	}
	r.Report(1, 2)
	r.Finish()
}

func TestReporterIsSafeForConcurrentUse(t *testing.T) {
	var out bytes.Buffer
	c := &clock{time.Unix(1000, 0)}
	r := progress.New(&out, c.now, line)
	c.t = c.t.Add(progress.Delay)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 200 {
				r.Report(int64(i*200+j), 1600)
			}
		}()
	}
	wg.Wait()
	r.Finish()
	if !strings.HasSuffix(out.String(), "\r") {
		t.Errorf("the line is not erased: %q", out.String())
	}
}
