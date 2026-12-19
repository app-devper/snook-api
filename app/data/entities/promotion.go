package entities

import (
	"slices"
	"time"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

type Promotion struct {
	Id          primitive.ObjectID `bson:"_id" json:"id"`
	Name        string             `bson:"name" json:"name"`
	Description string             `bson:"description" json:"description"`
	Type        string             `bson:"type" json:"type"`
	PlayHours   float64            `bson:"playHours" json:"playHours"`
	FreeHours   float64            `bson:"freeHours" json:"freeHours"`
	DiscountPct float64            `bson:"discountPct" json:"discountPct"`
	DiscountAmt float64            `bson:"discountAmt" json:"discountAmt"`
	TableTypes  []string           `bson:"tableTypes" json:"tableTypes"`
	StartDate   time.Time          `bson:"startDate" json:"startDate"`
	EndDate     time.Time          `bson:"endDate" json:"endDate"`
	Status      string             `bson:"status" json:"status"`
	CreatedBy   string             `bson:"createdBy" json:"-"`
	CreatedDate time.Time          `bson:"createdDate" json:"createdDate"`
	UpdatedBy   string             `bson:"updatedBy" json:"-"`
	UpdatedDate time.Time          `bson:"updatedDate" json:"-"`
}

// hallZone is the snooker hall's clock: Thailand, UTC+7 all year.
var hallZone = time.FixedZone("ICT", 7*60*60)

// PromotionDay is the hall's calendar day at now, in the form a Promotion's
// StartDate and EndDate are stored: midnight UTC of that date.
func PromotionDay(now time.Time) time.Time {
	y, m, d := now.In(hallZone).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// AvailableOn reports whether the Promotion may be applied at now to a Session
// on a Table of tableType: active, from the whole of its first day to the
// whole of its last in the hall, and for that Table Type when it names any.
func (p Promotion) AvailableOn(now time.Time, tableType string) bool {
	day := PromotionDay(now)
	if p.Status != "ACTIVE" || day.Before(p.StartDate) || day.After(p.EndDate) {
		return false
	}
	return len(p.TableTypes) == 0 || slices.Contains(p.TableTypes, tableType)
}
