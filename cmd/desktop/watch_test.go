package main

import (
	"testing"
	"time"

	"github.com/abcdlsj/hark/internal/core/model"
	"github.com/abcdlsj/hark/internal/core/store"
)

// An editor save, an agent writing YAML or an import script all land on disk
// without going through the app; the watcher is what turns that into a UI
// refresh.
func TestWatchChangesReportsExternalWrites(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	changes := make(chan struct{}, 4)
	stop := make(chan struct{})
	go watchChanges(st, stop, func() { changes <- struct{}{} }, 10*time.Millisecond)
	defer close(stop)

	// Let the baseline settle, then make sure a quiet workspace stays quiet.
	time.Sleep(60 * time.Millisecond)
	select {
	case <-changes:
		t.Fatal("reported a change without one")
	default:
	}

	api := model.API{ID: "orders/refund", Method: "GET", URL: "{{base_url}}/refund"}
	if err := st.Save(&api, "agent"); err != nil {
		t.Fatal(err)
	}

	select {
	case <-changes:
	case <-time.After(3 * time.Second):
		t.Fatal("external write was not reported")
	}
}
