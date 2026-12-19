package promotion

import "testing"

func TestPromotionDatesMustBeDaysInOrder(t *testing.T) {
	if _, _, err := parsePromotionDates("2026-12-01", "2026-12-31"); err != nil {
		t.Fatalf("a valid range was refused: %v", err)
	}
	for _, c := range [][2]string{
		{"2026-12-01T00:00:00Z", "2026-12-31"},
		{"2026-12-01", ""},
		{"2026-12-31", "2026-12-01"},
	} {
		if _, _, err := parsePromotionDates(c[0], c[1]); err == nil {
			t.Errorf("%v was accepted", c)
		}
	}
}
