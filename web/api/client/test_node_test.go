package client

import (
	"testing"

	"github.com/Aone2233/nekomari/database/dbcore"
	"github.com/Aone2233/nekomari/database/models"
)

// createNode stores a node in the database that the tests share. After the test it removes the
// node, with the events and the traffic that its reports have stored.
func createNode(t *testing.T, node models.Client) {
	t.Helper()
	db := dbcore.GetDBInstance()
	if err := db.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	t.Cleanup(func() {
		for _, err := range []error{
			db.Delete(&models.Client{}, "uuid = ?", node.UUID).Error,
			db.Delete(&models.Event{}, "client_uuid = ?", node.UUID).Error,
			db.Delete(&models.TrafficCycle{}, "client_uuid = ?", node.UUID).Error,
		} {
			if err != nil {
				t.Errorf("remove what %s left: %v", node.UUID, err)
			}
		}
	})
}
