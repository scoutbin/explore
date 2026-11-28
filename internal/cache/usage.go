package cache

import (
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"time"
)

// The usage record is how a call that wrote to the cache knows whether it may
// be over its cap without walking it. It is a header with the size a full walk
// measured and when, then one entry for the bytes each later call wrote, which
// an append keeps whole between concurrent calls.
const (
	usageFile   = "usage"
	usageHeader = 16
	usageEntry  = 8
	// maxUsageEntries bounds the record. A longer one is read as corrupt, which
	// ends in a walk that starts it over.
	maxUsageEntries = 1024
	// maxUsageBytes bounds one number of the record, so that no sum overflows.
	maxUsageBytes = 1 << 50
	// rewalkAfter is the age of a record at which the next call that writes
	// walks the cache again, so that what the record missed does not accumulate.
	rewalkAfter = 24 * time.Hour
)

func (c *Cache) usagePath() string { return filepath.Join(c.cfg.Dir, usageFile) }

// estimate returns the size the usage record says the cache has. A record that
// is missing, corrupt or old says nothing.
func (c *Cache) estimate(now time.Time) (int64, bool) {
	f, err := os.Open(c.usagePath())
	if err != nil {
		return 0, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, usageHeader+usageEntry*maxUsageEntries+1))
	if err != nil || len(data) < usageHeader || len(data) > usageHeader+usageEntry*maxUsageEntries || len(data)%usageEntry != 0 {
		return 0, false
	}
	walked := time.Unix(int64(binary.LittleEndian.Uint64(data[8:])), 0)
	if age := now.Sub(walked); age < 0 || age > rewalkAfter {
		return 0, false
	}
	var total int64
	for i := 0; i < len(data); i += usageEntry {
		if i == usageEntry {
			continue // the time of the walk
		}
		n := binary.LittleEndian.Uint64(data[i:])
		if n > maxUsageBytes {
			return 0, false
		}
		total += int64(n)
	}
	return total, true
}

// recordSize starts the usage record over with the size a walk measured.
func (c *Cache) recordSize(total int64, now time.Time) {
	rec := binary.LittleEndian.AppendUint64(nil, uint64(total))
	rec = binary.LittleEndian.AppendUint64(rec, uint64(now.Unix()))
	writeAtomic(c.usagePath(), rec)
}

// recordWrite adds the bytes a call wrote to the record. A record that is gone
// stays gone, and the next call that writes walks the cache.
func (c *Cache) recordWrite(n int64) {
	f, err := os.OpenFile(c.usagePath(), os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	f.Write(binary.LittleEndian.AppendUint64(nil, uint64(n)))
	f.Close()
}
