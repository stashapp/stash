package migrations

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/spf13/cast"
	"github.com/stashapp/stash/internal/manager/config"
	"github.com/stashapp/stash/pkg/logger"
	"github.com/stashapp/stash/pkg/sqlite"
)

// post88 moves the tagger's fingerprint submission queue from the UI config
// into scene_stash_ids.fingerprints_pending.
func post88(ctx context.Context, db *sqlx.DB) error {
	logger.Info("Running post-migration for schema version 88")

	c := config.GetInstance()
	orgPath := c.GetConfigFile()
	if orgPath == "" {
		// no config file to migrate (usually in a test)
		return nil
	}

	ui := c.GetUIConfiguration()
	queue, ok := takeFingerprintQueue(ui)
	if !ok {
		return nil
	}

	backupPath := fmt.Sprintf("%s.87.%s", orgPath, time.Now().Format("20060102_150405"))
	data, err := c.Marshal()
	if err != nil {
		return fmt.Errorf("failed to marshal backup config: %w", err)
	}
	logger.Infof("Backing up config to %s", backupPath)
	if err := os.WriteFile(backupPath, data, 0644); err != nil {
		return fmt.Errorf("failed to write backup config: %w", err)
	}

	if err := applyFingerprintQueue(ctx, db, queue); err != nil {
		return err
	}

	c.SetUIConfiguration(ui)
	if err := c.Write(); err != nil {
		return fmt.Errorf("failed to write config: %w", err)
	}

	return nil
}

// applyFingerprintQueue marks the queued scenes as pending for their endpoint.
func applyFingerprintQueue(ctx context.Context, db *sqlx.DB, queue map[string][]int) error {
	m := migrator{db: db}
	return m.withTxn(ctx, func(tx *sqlx.Tx) error {
		for endpoint, sceneIDs := range queue {
			slices.Sort(sceneIDs)
			sceneIDs = slices.Compact(sceneIDs)
			queued := int64(0)
			for _, id := range sceneIDs {
				// scenes no longer linked to the endpoint match no row and are dropped
				res, err := tx.Exec("UPDATE `scene_stash_ids` SET `fingerprints_pending` = 1 WHERE `scene_id` = ? AND `endpoint` = ?", id, endpoint)
				if err != nil {
					return fmt.Errorf("queueing scene %d for %s: %w", id, endpoint, err)
				}
				n, err := res.RowsAffected()
				if err != nil {
					return err
				}
				queued += n
			}
			logger.Infof("Moved %d queued fingerprint submissions for %s to the database, dropped %d no longer matched", queued, endpoint, int64(len(sceneIDs))-queued)
		}
		return nil
	})
}

// takeFingerprintQueue removes taggerConfig.fingerprintQueue from ui and returns
// its scene IDs by endpoint. ok is false if ui has no queue to remove.
func takeFingerprintQueue(ui map[string]interface{}) (queue map[string][]int, ok bool) {
	tagger, found := ui["taggerConfig"]
	if !found {
		return nil, false
	}
	taggerMap := cast.ToStringMap(tagger)
	raw, found := taggerMap["fingerprintQueue"]
	if !found {
		return nil, false
	}

	queue = make(map[string][]int)
	for endpoint, ids := range cast.ToStringMap(raw) {
		for _, v := range cast.ToSlice(ids) {
			id, err := strconv.Atoi(cast.ToString(v))
			// ids are only non-numeric if the config was hand-edited; not worth failing the migration
			if err != nil {
				logger.Warnf("Dropping invalid queued fingerprint scene id %v", v)
				continue
			}
			queue[endpoint] = append(queue[endpoint], id)
		}
	}

	delete(taggerMap, "fingerprintQueue")
	ui["taggerConfig"] = taggerMap
	return queue, true
}

func init() {
	sqlite.RegisterPostMigration(88, post88)
}
