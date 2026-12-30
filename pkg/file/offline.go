package file

import (
	"errors"
	"io"
	"path/filepath"
	"sync"

	"github.com/stashapp/stash/pkg/fsutil"
	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/models"
)

// IsRootOnline reports whether a library root that may be offline is currently available.
// The root is online only if it exists, is a directory, can be read and contains at least one entry.
// An empty directory is treated as offline, because an unmounted mount point is an empty directory.
func IsRootOnline(f models.FS, path string) bool {
	info, err := f.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}

	d, err := f.Open(path)
	if err != nil {
		return false
	}
	defer d.Close()

	entries, err := d.ReadDir(1)
	if err != nil && !errors.Is(err, io.EOF) {
		return false
	}

	return len(entries) > 0
}

// OfflineRoots tracks the availability of library roots that may be offline during a single task run.
// Files and folders under an offline root must be left untouched: they are not scanned, not marked
// missing and not treated as the source of a move.
//
// A root found offline stays offline for the rest of the run. A nil *OfflineRoots has no roots.
type OfflineRoots struct {
	fs      models.FS
	roots   []string
	mu      sync.Mutex
	offline map[string]bool
}

// NewOfflineRoots checks each of the given roots and logs those found offline.
// Returns nil if roots is empty.
func NewOfflineRoots(f models.FS, roots []string) *OfflineRoots {
	if len(roots) == 0 {
		return nil
	}

	ret := &OfflineRoots{
		fs:      f,
		offline: make(map[string]bool),
	}

	for _, r := range roots {
		r = filepath.Clean(r)
		ret.roots = append(ret.roots, r)
		if !IsRootOnline(f, r) {
			logger.Warnf("Library path %q is missing, empty or unreadable and may be offline. Leaving files under it untouched.", r)
			ret.offline[r] = true
		}
	}

	return ret
}

// IsOffline returns true if path is within a root that was found offline.
// It does not access the filesystem.
func (o *OfflineRoots) IsOffline(path string) bool {
	if o == nil {
		return false
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	for r := range o.offline {
		if fsutil.IsPathInDir(r, path) {
			return true
		}
	}

	return false
}

// Recheck checks again whether the roots containing path are online, and returns true if any
// of them is offline. It is called before marking a file or folder missing, so that a root
// that goes offline partway through a task is detected before its files are marked.
func (o *OfflineRoots) Recheck(path string) bool {
	if o == nil {
		return false
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	ret := false
	for _, r := range o.roots {
		if !fsutil.IsPathInDir(r, path) {
			continue
		}

		if o.offline[r] {
			ret = true
			continue
		}

		if !IsRootOnline(o.fs, r) {
			logger.Warnf("Library path %q went offline during the task. Leaving files under it untouched.", r)
			o.offline[r] = true
			ret = true
		}
	}

	return ret
}
