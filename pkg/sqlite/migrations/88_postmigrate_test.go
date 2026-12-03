package migrations

import (
	"reflect"
	"testing"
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
