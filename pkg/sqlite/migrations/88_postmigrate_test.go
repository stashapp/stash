package migrations

import (
	"context"
	"reflect"
	"testing"

	"github.com/jmoiron/sqlx"
)

func TestTakeFingerprintQueue(t *testing.T) {
	ui := map[string]interface{}{
		"taggerConfig": map[string]interface{}{
			"mode": "auto",
			"fingerprintQueue": map[string]interface{}{
				"https://a/graphql": []interface{}{"1", "2", "bad"},
				"https://b/graphql": []interface{}{"3"},
			},
		},
	}

	queue, ok := takeFingerprintQueue(ui)
	if !ok {
		t.Fatal("expected queue")
	}

	want := map[string][]int{
		"https://a/graphql": {1, 2},
		"https://b/graphql": {3},
	}
	if !reflect.DeepEqual(queue, want) {
		t.Errorf("queue = %v, want %v", queue, want)
	}

	tagger := ui["taggerConfig"].(map[string]interface{})
	if _, found := tagger["fingerprintQueue"]; found {
		t.Error("fingerprintQueue not removed")
	}
	if tagger["mode"] != "auto" {
		t.Error("other tagger settings lost")
	}

	if _, ok := takeFingerprintQueue(ui); ok {
		t.Error("expected no queue on second call")
	}
	if _, ok := takeFingerprintQueue(map[string]interface{}{}); ok {
		t.Error("expected no queue without taggerConfig")
	}
}

func TestApplyFingerprintQueue(t *testing.T) {
	db, err := sqlx.Connect("sqlite3ex", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	db.MustExec("CREATE TABLE `scene_stash_ids` (`scene_id` integer, `endpoint` varchar(255), `stash_id` varchar(36), `fingerprints_pending` boolean not null default '0')")
	db.MustExec("INSERT INTO `scene_stash_ids` (`scene_id`, `endpoint`, `stash_id`) VALUES (1, 'a', 'x'), (1, 'b', 'y'), (2, 'a', 'z')")

	// scene 3 has no stash id and scene 2 none for endpoint b: both skipped
	queue := map[string][]int{"a": {1, 1, 3}, "b": {1, 2}}
	if err := applyFingerprintQueue(context.Background(), db, queue); err != nil {
		t.Fatal(err)
	}

	var pending []string
	if err := db.Select(&pending, "SELECT `endpoint` || ':' || `scene_id` FROM `scene_stash_ids` WHERE `fingerprints_pending` = 1 ORDER BY 1"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"a:1", "b:1"}; !reflect.DeepEqual(pending, want) {
		t.Errorf("pending = %v, want %v", pending, want)
	}
}
