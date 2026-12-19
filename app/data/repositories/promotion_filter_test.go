package repositories

import (
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/bson"
)

func TestActivePromotionsAreTheOnesRunningOnTheHallsDay(t *testing.T) {
	lateOnTheLastDay := time.Date(2026, 12, 31, 23, 0, 0, 0, time.FixedZone("ICT", 7*60*60))
	hallDay := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)

	filter := activePromotionFilter("", lateOnTheLastDay)

	if got := filter["endDate"].(bson.M)["$gte"]; got != hallDay {
		t.Fatalf("endDate is compared with %v, want the hall's day %v", got, hallDay)
	}
	if got := filter["startDate"].(bson.M)["$lte"]; got != hallDay {
		t.Fatalf("startDate is compared with %v, want the hall's day %v", got, hallDay)
	}
}
