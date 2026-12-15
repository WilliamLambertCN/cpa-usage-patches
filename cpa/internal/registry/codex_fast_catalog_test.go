package registry

import (
	"slices"
	"testing"
)

func TestCodexFastAliasCatalogRefresh(t *testing.T) {
	original := GetCodexClientModelsJSON()
	t.Cleanup(func() {
		if _, err := loadCodexClientModelsFromBytes(original, "test cleanup"); err != nil {
			t.Error(err)
		}
	})

	const model = "gpt-future"
	entry := testCodexClientModel(model, 1)
	entry["service_tiers"] = []map[string]any{{"id": "priority"}}
	publish := func(wantRefresh bool) {
		t.Helper()
		changed, err := codexCatalogUpdater.publish(testCodexClientCatalog(t, entry))
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Equal(changed, []string{"codex"}); got != wantRefresh || (!wantRefresh && len(changed) != 0) {
			t.Fatalf("refresh providers = %v, want codex refresh: %t", changed, wantRefresh)
		}
	}
	publish(true)
	if !CodexClientModelSupportsPriority(" GPT-FUTURE ") {
		t.Fatal("new model's priority tier is missing")
	}
	entry["description"] = "Updated description"
	publish(false)
	entry["service_tiers"] = []map[string]any{{"id": "ultrafast"}}
	publish(true)
	if CodexClientModelSupportsPriority(model) {
		t.Fatal("model still advertises priority after it was removed")
	}
}
