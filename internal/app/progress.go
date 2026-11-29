package app

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/scoutbin/explore/internal/progress"
	"github.com/scoutbin/spine/term"
)

// reporter returns a progress line on stderr, or nil when stderr is not a
// terminal, so that a call whose stderr is read by a program prints none.
func (a *app) reporter(format func(done, total int64) string) *progress.Reporter {
	f, ok := a.env.Stderr.(*os.File)
	if !ok || !term.IsTerminal(f) {
		return nil
	}
	now := a.deps.Now
	if now == nil {
		now = time.Now
	}
	return progress.New(f, now, format)
}

func parsingLine(done, total int64) string {
	return fmt.Sprintf("explore: parsing %s/%s files", grouped(done), grouped(total))
}

func clearingLine(done, total int64) string {
	return fmt.Sprintf("explore: clearing cache %d/%d MB", done>>20, total>>20)
}

// grouped writes n with a comma between thousands.
func grouped(n int64) string {
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}
