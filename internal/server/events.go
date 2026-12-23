package server

import (
	"context"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/internal/eventlog"
	logger "github.com/Aone2233/nekomari/utils/log"
)

// pruneLifecycleEvents ages the events table out on the retention window.
//
// A failure here is logged and left for the next run rather than retried immediately: the rows are
// an operator timeline, and deleting them late costs nothing while a retry loop against a locked
// database would cost the panel's startup time.
func pruneLifecycleEvents(ctx context.Context) {
	pruneCtx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	deleted, err := eventlog.Prune(pruneCtx, dbcore.GetDBInstance(), time.Now().UTC())
	if err != nil {
		logger.Errorf("server", "Failed to prune lifecycle events: %v", err)
		return
	}
	if deleted > 0 {
		logger.Infof("server", "Lifecycle event retention deleted %d rows", deleted)
	}
}
