package file

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stashapp/stash/pkg/job"
	"github.com/stashapp/stash/pkg/models"
	"github.com/stashapp/stash/pkg/models/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func writeTestFile(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte("x"), 0644))
}

func TestIsRootOnline(t *testing.T) {
	tmp := t.TempDir()

	empty := filepath.Join(tmp, "empty")
	require.NoError(t, os.Mkdir(empty, 0755))

	nonEmpty := filepath.Join(tmp, "nonempty")
	writeTestFile(t, filepath.Join(nonEmpty, "a.mp4"))

	regular := filepath.Join(tmp, "regular")
	writeTestFile(t, regular)

	f := &OsFS{}
	assert.False(t, IsRootOnline(f, filepath.Join(tmp, "missing")), "missing")
	assert.False(t, IsRootOnline(f, empty), "empty directory")
	assert.False(t, IsRootOnline(f, regular), "not a directory")
	assert.True(t, IsRootOnline(f, nonEmpty), "non-empty directory")
}

func TestOfflineRootsNested(t *testing.T) {
	tmp := t.TempDir()
	local := filepath.Join(tmp, "media")
	nas := filepath.Join(local, "nas")
	writeTestFile(t, filepath.Join(local, "a.mp4"))
	require.NoError(t, os.Mkdir(nas, 0755))

	o := NewOfflineRoots(&OsFS{}, []string{nas})

	assert.True(t, o.IsOffline(nas))
	assert.True(t, o.IsOffline(filepath.Join(nas, "b.mp4")))
	assert.False(t, o.IsOffline(local))
	assert.False(t, o.IsOffline(filepath.Join(local, "a.mp4")))

	var nilRoots *OfflineRoots
	assert.False(t, nilRoots.IsOffline(nas))
	assert.False(t, nilRoots.Recheck(nas))
	assert.Nil(t, NewOfflineRoots(&OsFS{}, nil))
}

type offlineVerifyFixture struct {
	db      *mocks.Database
	root    string
	present *models.BaseFile
	deleted *models.BaseFile
}

// newOfflineVerifyFixture tracks two files under root. Only present is created on disk.
func newOfflineVerifyFixture(t *testing.T, root string) *offlineVerifyFixture {
	f := &offlineVerifyFixture{
		db:      mocks.NewDatabase(),
		root:    root,
		present: &models.BaseFile{ID: 1, Path: filepath.Join(root, "present.mp4")},
		deleted: &models.BaseFile{ID: 2, Path: filepath.Join(root, "deleted.mp4")},
	}

	db := f.db
	db.File.On("CountAllInPaths", mock.Anything, mock.Anything).Return(2, nil)
	db.Folder.On("CountAllInPaths", mock.Anything, mock.Anything).Return(0, nil)
	db.Folder.On("FindAllInPaths", mock.Anything, mock.Anything, mock.Anything, purgeBatchSize, 0).
		Return([]*models.Folder{}, nil).Once()
	db.File.On("FindAllInPaths", mock.Anything, mock.Anything, mock.Anything, purgeBatchSize, 0).
		Return([]models.File{f.present, f.deleted}, nil).Once()
	db.File.On("FindByZipFileID", mock.Anything, mock.Anything).Return([]models.File{}, nil)
	db.Folder.On("FindByZipFileID", mock.Anything, mock.Anything).Return([]*models.Folder{}, nil)

	return f
}

func (f *offlineVerifyFixture) run(t *testing.T, fsys models.FS, offlineCapable []string, options VerifyOptions) {
	v := &Verifier{
		FS:         fsys,
		Repository: NewRepository(f.db.Repository()),
	}
	options.PathFilter = acceptAllPathFilter{}
	options.OfflineRoots = NewOfflineRoots(fsys, offlineCapable)

	runInJob(t, func(ctx context.Context, progress *job.Progress) {
		v.Verify(ctx, options, progress)
	})
}

func TestVerifyOfflineCapableRootMissingMarksNothing(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nas")
	f := newOfflineVerifyFixture(t, root)

	f.run(t, &OsFS{}, []string{root}, VerifyOptions{})

	f.db.File.AssertNotCalled(t, "SetMissing", mock.Anything, mock.Anything, mock.Anything)
	f.db.Folder.AssertNotCalled(t, "SetMissing", mock.Anything, mock.Anything, mock.Anything)
}

func TestVerifyOfflineCapableRootEmptyMarksNothing(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nas")
	require.NoError(t, os.Mkdir(root, 0755))
	f := newOfflineVerifyFixture(t, root)

	f.run(t, &OsFS{}, []string{root}, VerifyOptions{})

	f.db.File.AssertNotCalled(t, "SetMissing", mock.Anything, mock.Anything, mock.Anything)
	f.db.Folder.AssertNotCalled(t, "SetMissing", mock.Anything, mock.Anything, mock.Anything)
}

func TestVerifyOfflineCapableRootEmptyPurgesNothing(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nas")
	require.NoError(t, os.Mkdir(root, 0755))
	f := newOfflineVerifyFixture(t, root)

	f.run(t, &OsFS{}, []string{root}, VerifyOptions{PurgeMissing: true})

	f.db.File.AssertNotCalled(t, "Destroy", mock.Anything, mock.Anything)
	f.db.File.AssertNotCalled(t, "SetMissing", mock.Anything, mock.Anything, mock.Anything)
}

func TestVerifyOfflineCapableRootOnlineMarksDeletedFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nas")
	f := newOfflineVerifyFixture(t, root)
	writeTestFile(t, f.present.Path)

	f.db.File.On("SetMissing", mock.Anything, f.deleted.ID, mock.MatchedBy(func(t *time.Time) bool { return t != nil })).
		Return(nil).Once()

	f.run(t, &OsFS{}, []string{root}, VerifyOptions{})

	f.db.File.AssertExpectations(t)
	f.db.File.AssertNotCalled(t, "SetMissing", mock.Anything, f.present.ID, mock.Anything)
}

func TestVerifyMissingRootWithoutOfflineCapableMarksFiles(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nas")
	f := newOfflineVerifyFixture(t, root)

	f.db.File.On("SetMissing", mock.Anything, f.present.ID, mock.Anything).Return(nil).Once()
	f.db.File.On("SetMissing", mock.Anything, f.deleted.ID, mock.Anything).Return(nil).Once()

	f.run(t, &OsFS{}, nil, VerifyOptions{})

	f.db.File.AssertExpectations(t)
}

// unmountingFS simulates a root that is unmounted after the given number of directory reads of it.
type unmountingFS struct {
	OsFS
	root      string
	readsLeft int
	unmounted bool
}

func (f *unmountingFS) Open(name string) (fs.ReadDirFile, error) {
	if name == f.root {
		if f.readsLeft == 0 {
			f.unmounted = true
		}
		f.readsLeft--
	}
	if f.unmounted {
		return nil, fs.ErrNotExist
	}
	return f.OsFS.Open(name)
}

func (f *unmountingFS) Stat(name string) (fs.FileInfo, error) {
	if f.unmounted {
		return nil, fs.ErrNotExist
	}
	return f.OsFS.Stat(name)
}

func (f *unmountingFS) Lstat(name string) (fs.FileInfo, error) {
	if f.unmounted {
		return nil, fs.ErrNotExist
	}
	return f.OsFS.Lstat(name)
}

func TestVerifyOfflineCapableRootGoingOfflineMidTaskMarksNothing(t *testing.T) {
	root := filepath.Join(t.TempDir(), "nas")
	f := newOfflineVerifyFixture(t, root)
	writeTestFile(t, f.present.Path)

	// online for the initial check, unmounted before the first file is assessed
	fsys := &unmountingFS{root: root, readsLeft: 1}
	f.run(t, fsys, []string{root}, VerifyOptions{})

	assert.True(t, fsys.unmounted)
	f.db.File.AssertNotCalled(t, "SetMissing", mock.Anything, mock.Anything, mock.Anything)
}

func TestScannerHandleRenameIgnoresFileUnderOfflineRoot(t *testing.T) {
	ctx := context.Background()
	db := mocks.NewDatabase()

	root := filepath.Join(t.TempDir(), "nas")
	require.NoError(t, os.Mkdir(root, 0755))

	fp := models.Fingerprint{Type: models.FingerprintTypeOshash, Fingerprint: "oshash"}
	other := &models.BaseFile{ID: 1, Path: filepath.Join(root, "a.mp4"), Fingerprints: []models.Fingerprint{fp}}

	scanner := Scanner{
		FS:           &OsFS{},
		Repository:   Repository{TxnManager: db, File: db.File, Folder: db.Folder},
		OfflineRoots: NewOfflineRoots(&OsFS{}, []string{root}),
	}

	copied := &models.BaseFile{Path: "/local/a.mp4", Basename: "a.mp4"}
	db.File.On("FindByFingerprint", mock.Anything, fp).Return([]models.File{other}, nil).Once()

	renamed, err := scanner.handleRename(ctx, copied, []models.Fingerprint{fp}, "")
	require.NoError(t, err)
	assert.Nil(t, renamed)

	db.File.AssertExpectations(t)
	db.File.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
}
