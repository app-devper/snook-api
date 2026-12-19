package entities

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	t, _ := time.Parse("2006-01-02", s)
	return t
}

var hall = time.FixedZone("ICT", 7*60*60)

func TestAPromotionRunsFromTheStartOfItsFirstDayToTheEndOfItsLastInTheHall(t *testing.T) {
	promo := Promotion{Status: "ACTIVE", StartDate: day("2026-12-01"), EndDate: day("2026-12-31")}
	cases := []struct {
		at   time.Time
		want bool
	}{
		{time.Date(2026, 11, 30, 23, 0, 0, 0, hall), false},
		{time.Date(2026, 12, 1, 6, 0, 0, 0, hall), true},
		{time.Date(2026, 12, 31, 23, 0, 0, 0, hall), true},
		{time.Date(2027, 1, 1, 0, 30, 0, 0, hall), false},
	}
	for _, c := range cases {
		if got := promo.AvailableOn(c.at, "Pool"); got != c.want {
			t.Errorf("AvailableOn(%v) = %v, want %v", c.at, got, c.want)
		}
	}
}

func TestAPromotionIsOnlyForItsTableTypesAndOnlyWhileActive(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, hall)
	promo := Promotion{Status: "ACTIVE", StartDate: day("2026-12-01"), EndDate: day("2026-12-31"), TableTypes: []string{"Snooker"}}

	if promo.AvailableOn(now, "Pool") {
		t.Error("a Promotion for Snooker tables was offered on a Pool table")
	}
	if !promo.AvailableOn(now, "Snooker") {
		t.Error("a Promotion was refused on its own Table Type")
	}
	promo.Status = "INACTIVE"
	if promo.AvailableOn(now, "Snooker") {
		t.Error("an inactive Promotion was offered")
	}
}
