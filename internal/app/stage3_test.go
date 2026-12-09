package app

import (
	"testing"
	"time"
)

func TestSetupFirstLibraryAutomaticallyScans(t *testing.T) {
	env := newScanTestEnv(t)
	env.writeMedia(t, "Film (2020).mkv")
	env.completeSetup(t)

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		var count int
		_ = env.database.Read.QueryRowContext(env.ctx, "SELECT count(*) FROM items WHERE title='Film'").Scan(&count)
		if count == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("initial library was not automatically scanned")
}
