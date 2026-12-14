package repositories

import (
	"testing"

	"snook/app/data/entities"
)

// A Move changes the Session's Table, and with it the rate Close charges:
// every field Move sets must be saved.
func TestSessionUpdateSavesWhatAMoveChanges(t *testing.T) {
	set := sessionUpdate(entities.TableSession{TableName: "T2", TableType: "VIP", RatePerHour: 200})

	for field, want := range map[string]any{"tableName": "T2", "tableType": "VIP", "ratePerHour": 200.0} {
		if set[field] != want {
			t.Errorf("$set[%q] = %v, want %v", field, set[field], want)
		}
	}
}
