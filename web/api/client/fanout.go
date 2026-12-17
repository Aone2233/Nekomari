package client

import (
	"context"
	"time"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
	"github.com/Aone2233/nekomari/internal/fanout"
	"github.com/Aone2233/nekomari/internal/metricstore"
	"github.com/Aone2233/nekomari/internal/pingguard"
	v2 "github.com/Aone2233/nekomari/protocol/v2"
	"github.com/Aone2233/nekomari/utils"
	logger "github.com/Aone2233/nekomari/utils/log"
)

// followerDeps is the small surface the fan-out needs from the panel, named so
// the fixture can drive the whole path without a database or a live Agent.
type followerDeps struct {
	load   func(ctx context.Context, ids []uint) ([]models.PingTask, error)
	guard  func(ctx context.Context, ids []uint, fn func() error) error
	locked func(ctx context.Context, id uint) error
	write  func(ctx context.Context, record models.PingRecord) error
}

func productionFollowerDeps() followerDeps {
	return followerDeps{
		load: func(ctx context.Context, ids []uint) ([]models.PingTask, error) {
			var rows []models.PingTask
			err := dbcore.GetDBInstance().WithContext(ctx).Where("id IN ?", ids).Find(&rows).Error
			return rows, err
		},
		guard: pingguard.WithMany,
		locked: func(ctx context.Context, id uint) error {
			return pingguard.CheckNotReserved(ctx, dbcore.GetDBInstance(), id)
		},
		write: metricstore.WritePingRecord,
	}
}

// fanoutPingFollowers writes a follower's record from the leader's result, once
// per planned cycle and role. The leader's own record is written by the caller
// before this runs, so a failure here can never lose the measurement the Agent
// actually reported. Returns how many follower records were written.
func fanoutPingFollowers(ctx context.Context, clientUUID string, params v2.PingResultParams) int {
	return fanoutPingFollowersWith(ctx, clientUUID, params, productionFollowerDeps(), fanout.Default)
}

// fanoutPingFollowersWith is the injectable form: same rules, testable deps.
func fanoutPingFollowersWith(ctx context.Context, clientUUID string, params v2.PingResultParams, deps followerDeps, ledger *fanout.Ledger) int {
	if ctx == nil || clientUUID == "" || params.TaskID == 0 || ledger == nil {
		return 0
	}
	entry, ok := ledger.Consume(fanout.Key{Client: clientUUID, Leader: params.TaskID}, params.Ticket, params.Role, time.Now())
	if !ok || len(entry.Followers) == 0 {
		return 0
	}
	rows, err := deps.load(ctx, entry.Followers)
	if err != nil {
		logger.Errorf("client-api", "fanout: reading the followers of task %d: %v", params.TaskID, err)
		return 0
	}
	byID := make(map[uint]models.PingTask, len(rows))
	for _, row := range rows {
		byID[row.Id] = row
	}
	writable := followerTargets(entry, byID, clientUUID)
	if len(writable) == 0 {
		return 0
	}
	written := 0
	guardErr := deps.guard(ctx, writable, func() error {
		for _, id := range writable {
			if deps.locked != nil {
				if err := deps.locked(ctx, id); err != nil {
					fanout.AddDroppedReserved()
					continue
				}
			}
			record := newPingRecordWithStats(clientUUID, id, params.PingType, params.Role, params.Family,
				params.Value, params.ValueUS, pingStatsFromParams(params), time.Now().UTC())
			if err := deps.write(ctx, record); err != nil {
				logger.Errorf("client-api", "fanout: writing follower task %d: %v", id, err)
				continue
			}
			fanout.AddWritten()
			written++
		}
		return nil
	})
	if guardErr != nil {
		logger.Errorf("client-api", "fanout: guarding the followers of task %d: %v", params.TaskID, guardErr)
	}
	return written
}

// followerTargets keeps the followers that may still receive this result: the
// row must exist, describe the same probe it described at dispatch time, and
// still apply to this node. Each rejection has its own counter because the
// canary has to tell a defunct plan from a healthy one.
func followerTargets(entry fanout.Entry, byID map[uint]models.PingTask, clientUUID string) []uint {
	writable := make([]uint, 0, len(entry.Followers))
	for _, id := range entry.Followers {
		task, exists := byID[id]
		if !exists {
			fanout.AddDroppedMembership()
			continue
		}
		identity, mergeable := utils.ProbeIdentityOf(task)
		if !mergeable || identity.Key() != entry.Identity {
			fanout.AddDroppedIdentity()
			continue
		}
		if !task.AppliesToClient(clientUUID) {
			fanout.AddDroppedMembership()
			continue
		}
		writable = append(writable, id)
	}
	return writable
}
