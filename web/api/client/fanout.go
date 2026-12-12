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

// fanoutPingFollowers writes a follower's record from the leader's result, once
// per planned cycle and role. The leader's own record is written by the caller
// before this runs, so a failure here can never lose the measurement the Agent
// actually reported.
//
// Each follower is re-read and re-checked: a task edited between dispatch and
// result must not inherit a measurement of its old definition, and a node that
// no longer applies to the task must not get a point.
func fanoutPingFollowers(ctx context.Context, clientUUID string, params v2.PingResultParams) {
	if ctx == nil || clientUUID == "" || params.TaskID == 0 {
		return
	}
	entry, ok := fanout.Default.Consume(fanout.Key{Client: clientUUID, Leader: params.TaskID}, params.Role, time.Now())
	if !ok || len(entry.Followers) == 0 {
		return
	}
	db := dbcore.GetDBInstance()
	var rows []models.PingTask
	if err := db.WithContext(ctx).Where("id IN ?", entry.Followers).Find(&rows).Error; err != nil {
		logger.Errorf("client-api", "fanout: reading the followers of task %d: %v", params.TaskID, err)
		return
	}
	byID := make(map[uint]models.PingTask, len(rows))
	for _, row := range rows {
		byID[row.Id] = row
	}
	writable := followerTargets(entry, byID, clientUUID)
	if len(writable) == 0 {
		return
	}
	if err := pingguard.WithMany(ctx, writable, func() error {
		for _, id := range writable {
			if err := pingguard.CheckNotReserved(ctx, db, id); err != nil {
				fanout.AddDroppedReserved()
				continue
			}
			record := newPingRecordWithStats(clientUUID, id, params.PingType, params.Role, params.Family,
				params.Value, params.ValueUS, pingStatsFromParams(params), time.Now().UTC())
			if err := metricstore.WritePingRecord(ctx, record); err != nil {
				logger.Errorf("client-api", "fanout: writing follower task %d: %v", id, err)
				continue
			}
			fanout.AddWritten()
		}
		return nil
	}); err != nil {
		logger.Errorf("client-api", "fanout: guarding the followers of task %d: %v", params.TaskID, err)
	}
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
