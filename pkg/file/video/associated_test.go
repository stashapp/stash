package video

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stashapp/stash/pkg/models"
	"github.com/stretchr/testify/assert"
)

type fakeCaptionFinder []*models.VideoCaption

func (f fakeCaptionFinder) GetCaptions(ctx context.Context, fileID models.FileID) ([]*models.VideoCaption, error) {
	return f, nil
}

func TestGetAssociatedFilePaths(t *testing.T) {
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "scene.mp4")

	touch := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, nil, 0644); err != nil {
			t.Fatal(err)
		}
		return p
	}

	touch("scene.mp4")
	funscript := touch("scene.funscript")
	enSrt := touch("scene.en.srt")
	vtt := touch("scene.vtt")

	captions := fakeCaptionFinder{
		{LanguageCode: "en", Filename: "scene.en.srt", CaptionType: "srt"},
		{LanguageCode: LangUnknown, Filename: "scene.vtt", CaptionType: "vtt"},
		// stale database entry: file no longer exists
		{LanguageCode: "de", Filename: "scene.de.srt", CaptionType: "srt"},
	}

	f := &models.VideoFile{BaseFile: &models.BaseFile{ID: 1, Path: videoPath}}

	got, err := GetAssociatedFilePaths(context.Background(), captions, f)
	assert.NoError(t, err)
	assert.Equal(t, []string{funscript, enSrt, vtt}, got)

	// files inside zip archives have no associated files on disk
	zipID := models.FileID(2)
	zipped := &models.VideoFile{BaseFile: &models.BaseFile{ID: 1, Path: videoPath, DirEntry: models.DirEntry{ZipFileID: &zipID}}}
	got, err = GetAssociatedFilePaths(context.Background(), captions, zipped)
	assert.NoError(t, err)
	assert.Empty(t, got)

	// no funscript, no captions
	os.Remove(funscript)
	got, err = GetAssociatedFilePaths(context.Background(), fakeCaptionFinder{}, f)
	assert.NoError(t, err)
	assert.Empty(t, got)
}
