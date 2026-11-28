package walk

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"path"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/scoutbin/explore/internal/lang"
	"github.com/scoutbin/explore/internal/text"
)

const (
	// inspectChunk is how many neighbouring files a worker takes at a time, so
	// that files of one directory share its open handle.
	inspectChunk = 32
	// workersPerCPU oversubscribes the CPUs, because inspecting a file mostly
	// waits for the file system.
	workersPerCPU = 4
)

// candidate is a file the walk found, still to be looked at. info is nil when
// it has not been stat'ed.
type candidate struct {
	rel, target string
	info        fs.FileInfo
}

// Verdict is what looking at a file found.
type Verdict uint8

const (
	// Dropped is a file that is gone or not a regular file.
	Dropped Verdict = iota
	// Listed is a file that can be searched.
	Listed
	// Binary is a file left out without a count.
	Binary
	TooBig
	NotUTF8
	LongLines
)

// Judged is a file that was looked at, with the verdict. The fields of File are
// those of the stat the verdict rests on, and Lang is set for a listed file.
type Judged struct {
	File    File
	Verdict Verdict
}

type inspected struct {
	file    File
	verdict Verdict
}

// inspect looks at the queued files in parallel and returns those that can be
// searched in queue order, counting the others by reason. judged is every file
// that was looked at, in queue order. Every worker reads
// into one buffer of its own, so memory depends on the worker count.
func (w *walker) inspect() (files []File, judged []Judged, err error) {
	out := make([]inspected, len(w.queue))
	errs := make([]error, len(w.queue))
	var next atomic.Int64
	var failed atomic.Bool
	var wg sync.WaitGroup
	for range min(workersPerCPU*runtime.GOMAXPROCS(0), (len(w.queue)+inspectChunk-1)/inspectChunk) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var buf bytes.Buffer
			for !failed.Load() {
				lo := int(next.Add(inspectChunk)) - inspectChunk
				if lo >= len(w.queue) {
					return
				}
				for i := lo; i < min(lo+inspectChunk, len(w.queue)); i++ {
					var err error
					if out[i], err = w.look(&buf, w.queue[i]); err != nil {
						errs[i] = err
						failed.Store(true)
						return
					}
				}
			}
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, nil, err
		}
	}
	files = make([]File, 0, len(out))
	judged = make([]Judged, 0, len(out))
	for _, o := range out {
		if o.verdict != Dropped {
			judged = append(judged, Judged{o.file, o.verdict})
		}
		switch o.verdict {
		case Listed:
			files = append(files, o.file)
		case TooBig:
			w.cov.Skipped.Size++
		case NotUTF8:
			w.cov.Skipped.Encoding++
		case LongLines:
			w.cov.Skipped.LongLines++
		}
	}
	return files, judged, nil
}

// look reads one file and says whether it can be searched. A file that vanished
// is dropped. info is stat'ed through the open file when it is nil, unless the
// name says the file is never read, or Known is asked, which both stat it first.
func (w *walker) look(buf *bytes.Buffer, c candidate) (inspected, error) {
	info := c.info
	if info == nil && (w.known != nil || text.BinaryName(c.rel)) {
		var err error
		if info, err = w.fsys.Stat(fsPath(c.target)); err != nil {
			return inspected{}, ignoreGone(err)
		}
	}
	if info != nil {
		file := fileOf(c.rel, info)
		switch {
		case !info.Mode().IsRegular():
			return inspected{}, nil
		case info.Size() > text.MaxSize:
			return inspected{file, TooBig}, nil
		case text.BinaryName(c.rel):
			return inspected{file, Binary}, nil
		case w.known != nil:
			if v, l, ok := w.known(file); ok {
				file.Lang = l
				return inspected{file, v}, nil
			}
		}
	}
	f, err := w.fsys.Open(fsPath(c.target))
	if err != nil {
		return inspected{}, ignoreGone(err)
	}
	defer f.Close()
	if info == nil {
		if info, err = f.Stat(); err != nil {
			return inspected{}, ignoreGone(err)
		}
		switch {
		case !info.Mode().IsRegular():
			return inspected{}, nil
		case info.Size() > text.MaxSize:
			return inspected{fileOf(c.rel, info), TooBig}, nil
		}
	}
	file := fileOf(c.rel, info)
	buf.Reset()
	if _, err := buf.ReadFrom(io.LimitReader(f, text.MaxSize+1)); err != nil {
		return inspected{}, ignoreGone(err)
	}
	data := buf.Bytes()
	if len(data) > text.MaxSize {
		return inspected{file, TooBig}, nil
	}
	switch text.Inspect(data) {
	case text.Binary:
		return inspected{file, Binary}, nil
	case text.Encoding:
		return inspected{file, NotUTF8}, nil
	case text.LongLines:
		return inspected{file, LongLines}, nil
	}
	if l, ok := lang.Detect(path.Base(c.rel), data[:min(len(data), 256)]); ok {
		file.Lang = l.ID
	}
	return inspected{file, Listed}, nil
}

func fileOf(rel string, info fs.FileInfo) File {
	f := File{Path: rel, Size: info.Size(), ModTime: info.ModTime().UnixNano()}
	f.Inode, f.Ctime = fileID(info)
	return f
}

func ignoreGone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
