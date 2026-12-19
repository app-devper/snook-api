package usecase

import (
	"math"
	"net/http"
	"snook/app/core/errcode"
	"snook/app/data/entities"
	"snook/app/data/repositories"
	"snook/app/domain/request"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func OpenTable(sessionEntity repositories.ITableSession, tableEntity repositories.ITable) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req request.OpenTable
		if err := ctx.ShouldBindJSON(&req); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, err.Error())
			return
		}
		tableId, err := primitive.ObjectIDFromHex(req.TableId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid tableId")
			return
		}
		table, err := tableEntity.GetTableById(tableId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "table not found")
			return
		}
		if table.Status != "AVAILABLE" {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "table is not available")
			return
		}
		userId := ctx.GetString("UserId")
		session := entities.TableSession{
			TableId:     tableId,
			TableName:   table.Name,
			TableType:   table.Type,
			RatePerHour: table.RatePerHour,
			Status:      "ACTIVE",
			StartTime:   time.Now(),
			CreatedBy:   userId,
		}
		result, err := sessionEntity.CreateTableSession(session)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, err.Error())
			return
		}
		_ = tableEntity.UpdateTableStatus(tableId, "IN_USE")
		ctx.JSON(http.StatusCreated, result)
	}
}

func CloseTable(sessionEntity repositories.ITableSession, tableEntity repositories.ITable, orderEntity repositories.ITableOrder, paymentEntity repositories.IPayment, creditorEntity repositories.ICreditor, promotionEntity repositories.IPromotion) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		sessionId, err := primitive.ObjectIDFromHex(ctx.Param("sessionId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid sessionId")
			return
		}
		session, err := sessionEntity.GetTableSessionById(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session not found")
			return
		}
		if session.Status == "CLOSED" {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session already closed")
			return
		}
		var req request.CloseTable
		if err := ctx.ShouldBindJSON(&req); err == nil {
			session.Discount = req.Discount
			session.Note = req.Note
		}
		orders, err := orderEntity.GetOrdersBySessionId(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusInternalServerError, errcode.TS_INTERNAL_001, "cannot read the Session's orders")
			return
		}
		payments, err := paymentEntity.GetPaymentsBySessionId(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusInternalServerError, errcode.TS_INTERNAL_001, "cannot read the Session's payments")
			return
		}
		now := time.Now()
		session = endPause(session, now)
		session.EndTime = &now
		totalMins := playedMinutes(session, now)
		session.DurationMins = math.Round(totalMins*100) / 100

		// Use frontend-provided tableCharge if available, otherwise calculate
		if req.TableCharge != nil && *req.TableCharge >= session.RatePerHour {
			session.TableCharge = math.Round(*req.TableCharge*100) / 100
		} else {
			session.TableCharge = tableChargeFor(totalMins, session.RatePerHour)
		}

		// Recalculate promotion discount at close time
		if session.PromotionId != nil {
			promo, promoErr := promotionEntity.GetPromotionById(*session.PromotionId)
			if promoErr == nil {
				promoDiscount := 0.0
				switch promo.Type {
				case "FREE_HOURS":
					if promo.PlayHours > 0 && (totalMins/60) >= promo.PlayHours {
						promoDiscount = promo.FreeHours * session.RatePerHour
					}
				case "DISCOUNT_PCT":
					promoDiscount = math.Round(session.TableCharge*promo.DiscountPct) / 100
				case "DISCOUNT_AMT":
					promoDiscount = promo.DiscountAmt
				}
				session.PromotionDiscount = math.Round(promoDiscount*100) / 100
			}
		}

		foodTotal := 0.0
		for _, o := range orders {
			foodTotal += o.Total
		}
		session.FoodTotal = foodTotal
		session.GrandTotal = session.TableCharge + session.FoodTotal - session.Discount - session.PromotionDiscount
		if session.GrandTotal < 0 {
			session.GrandTotal = 0
		}

		// Sum existing payments
		paidTotal := 0.0
		for _, p := range payments {
			paidTotal += p.Amount
		}

		// Auto-create final payment for remaining balance
		remaining := math.Round((session.GrandTotal-paidTotal)*100) / 100
		if remaining > 0 {
			payType := req.PaymentType
			if payType == "" {
				payType = "CASH"
			}
			userId := ctx.GetString("UserId")
			customer := strings.TrimSpace(req.PaymentNote)
			if payType == entities.PaymentOutstanding && customer == "" {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "customer name is required to leave the rest on a Tab")
				return
			}
			final := entities.Payment{
				SessionId:   sessionId,
				Type:        payType,
				Amount:      remaining,
				Note:        req.PaymentNote,
				CreatedBy:   userId,
				CreatedDate: now,
			}
			var payErr error
			if payType == entities.PaymentOutstanding {
				_, payErr = repositories.RecordOutstanding(paymentEntity, creditorEntity, final, customer)
			} else {
				_, payErr = paymentEntity.CreatePayment(final)
			}
			if payErr != nil {
				errcode.Abort(ctx, http.StatusInternalServerError, errcode.TS_INTERNAL_001, "failed to record the payment: "+payErr.Error())
				return
			}
		}

		session.Status = "CLOSED"
		userId := ctx.GetString("UserId")
		session.UpdatedBy = userId
		if err := sessionEntity.UpdateTableSession(sessionId, session); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, err.Error())
			return
		}
		_ = tableEntity.UpdateTableStatus(session.TableId, "AVAILABLE")
		ctx.JSON(http.StatusOK, session)
	}
}

func PauseTable(sessionEntity repositories.ITableSession) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		sessionId, err := primitive.ObjectIDFromHex(ctx.Param("sessionId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid sessionId")
			return
		}
		session, err := sessionEntity.GetTableSessionById(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session not found")
			return
		}
		if session.Status != "ACTIVE" {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session is not active")
			return
		}
		now := time.Now()
		session.PausedAt = &now
		session.Status = "PAUSED"
		if err := sessionEntity.UpdateTableSession(sessionId, session); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, session)
	}
}

func ResumeTable(sessionEntity repositories.ITableSession) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		sessionId, err := primitive.ObjectIDFromHex(ctx.Param("sessionId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid sessionId")
			return
		}
		session, err := sessionEntity.GetTableSessionById(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session not found")
			return
		}
		if session.Status != "PAUSED" || session.PausedAt == nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session is not paused")
			return
		}
		session = endPause(session, time.Now())
		session.Status = "ACTIVE"
		if err := sessionEntity.UpdateTableSession(sessionId, session); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, session)
	}
}

func TransferTable(sessionEntity repositories.ITableSession, tableEntity repositories.ITable) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		sessionId, err := primitive.ObjectIDFromHex(ctx.Param("sessionId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid sessionId")
			return
		}
		var req request.TransferTable
		if err := ctx.ShouldBindJSON(&req); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, err.Error())
			return
		}
		newTableId, err := primitive.ObjectIDFromHex(req.NewTableId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid newTableId")
			return
		}
		session, err := sessionEntity.GetTableSessionById(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session not found")
			return
		}
		if session.Status == "CLOSED" {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session already closed")
			return
		}
		newTable, err := tableEntity.GetTableById(newTableId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "new table not found")
			return
		}
		if newTable.Status != "AVAILABLE" {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "new table is not available")
			return
		}
		oldTableId := session.TableId
		session.TableId = newTableId
		session.TableName = newTable.Name
		session.TableType = newTable.Type
		session.RatePerHour = newTable.RatePerHour
		userId := ctx.GetString("UserId")
		session.UpdatedBy = userId
		if err := sessionEntity.UpdateTableSession(sessionId, session); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, err.Error())
			return
		}
		_ = tableEntity.UpdateTableStatus(oldTableId, "AVAILABLE")
		_ = tableEntity.UpdateTableStatus(newTableId, "IN_USE")
		ctx.JSON(http.StatusOK, session)
	}
}

func ApplyPromotionToSession(sessionEntity repositories.ITableSession, promotionEntity repositories.IPromotion) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		sessionId, err := primitive.ObjectIDFromHex(ctx.Param("sessionId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid sessionId")
			return
		}
		var req request.ApplyPromotion
		if err := ctx.ShouldBindJSON(&req); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, err.Error())
			return
		}
		promotionId, err := primitive.ObjectIDFromHex(req.PromotionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid promotionId")
			return
		}
		session, err := sessionEntity.GetTableSessionById(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session not found")
			return
		}
		if session.Status == "CLOSED" {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session already closed")
			return
		}
		promo, err := promotionEntity.GetPromotionById(promotionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "promotion not found")
			return
		}
		if !promo.AvailableOn(time.Now(), session.TableType) {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "promotion is not available for this table today")
			return
		}
		// Calculate promotion discount based on type
		promoDiscount := 0.0
		now := time.Now()
		elapsed := playedMinutes(endPause(session, now), now)
		switch promo.Type {
		case "FREE_HOURS":
			if promo.PlayHours > 0 && (elapsed/60) >= promo.PlayHours {
				promoDiscount = promo.FreeHours * session.RatePerHour
			}
		case "DISCOUNT_PCT":
			currentCharge := tableChargeFor(elapsed, session.RatePerHour)
			promoDiscount = math.Round(currentCharge*promo.DiscountPct) / 100
		case "DISCOUNT_AMT":
			promoDiscount = promo.DiscountAmt
		}
		session.PromotionId = &promotionId
		session.PromotionName = promo.Name
		session.PromotionDiscount = math.Round(promoDiscount*100) / 100
		session.UpdatedBy = ctx.GetString("UserId")
		if err := sessionEntity.UpdateTableSession(sessionId, session); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, session)
	}
}

func GetTableSessions(sessionEntity repositories.ITableSession) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		startDate := ctx.Query("startDate")
		endDate := ctx.Query("endDate")
		start, err := time.Parse("2006-01-02", startDate)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid startDate")
			return
		}
		end, err := time.Parse("2006-01-02", endDate)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid endDate")
			return
		}
		end = end.Add(24*time.Hour - time.Nanosecond)
		sessions, err := sessionEntity.GetTableSessions(start, end)
		if err != nil {
			errcode.Abort(ctx, http.StatusInternalServerError, errcode.TS_INTERNAL_001, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, sessions)
	}
}

func GetTableSessionById(sessionEntity repositories.ITableSession, orderEntity repositories.ITableOrder, paymentEntity repositories.IPayment) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		sessionId, err := primitive.ObjectIDFromHex(ctx.Param("sessionId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid sessionId")
			return
		}
		session, err := sessionEntity.GetTableSessionById(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_002, "session not found")
			return
		}
		orders, _ := orderEntity.GetOrdersBySessionId(sessionId)
		payments, _ := paymentEntity.GetPaymentsBySessionId(sessionId)
		detail := entities.TableSessionDetail{
			Id: session.Id, TableId: session.TableId, TableName: session.TableName,
			TableType: session.TableType, RatePerHour: session.RatePerHour,
			Status: session.Status, StartTime: session.StartTime, EndTime: session.EndTime,
			PausedAt: session.PausedAt, TotalPausedMins: session.TotalPausedMins,
			DurationMins: session.DurationMins, TableCharge: session.TableCharge,
			FoodTotal: session.FoodTotal, Discount: session.Discount,
			PromotionId: session.PromotionId, PromotionName: session.PromotionName,
			PromotionDiscount: session.PromotionDiscount, GrandTotal: session.GrandTotal,
			Note: session.Note, CreatedDate: session.CreatedDate,
			Orders: orders, Payments: payments,
		}
		ctx.JSON(http.StatusOK, detail)
	}
}

func GetActiveSessionByTableId(sessionEntity repositories.ITableSession) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		tableId, err := primitive.ObjectIDFromHex(ctx.Param("tableId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.TS_BAD_REQUEST_001, "invalid tableId")
			return
		}
		session, err := sessionEntity.GetActiveSessionByTableId(tableId)
		if err != nil {
			ctx.JSON(http.StatusOK, nil)
			return
		}
		ctx.JSON(http.StatusOK, session)
	}
}

// endPause adds a pause that is under way to the Session's paused minutes and
// clears it, so time spent Paused is never charged (glossary: Pause).
func endPause(session entities.TableSession, now time.Time) entities.TableSession {
	if session.PausedAt == nil {
		return session
	}
	ended := session
	ended.TotalPausedMins += now.Sub(*session.PausedAt).Minutes()
	ended.PausedAt = nil
	return ended
}

// playedMinutes is the Session's chargeable time up to now, never negative.
func playedMinutes(session entities.TableSession, now time.Time) float64 {
	return math.Max(0, now.Sub(session.StartTime).Minutes()-session.TotalPausedMins)
}

// minimumChargedMinutes is the least time a Session is charged for.
const minimumChargedMinutes = 60

// tableChargeFor is the Table Charge for played minutes: started hours at
// the rate, with a one-hour minimum.
func tableChargeFor(minutes float64, ratePerHour float64) float64 {
	billable := math.Max(minutes, minimumChargedMinutes)
	hours := math.Round((billable/60)*1e6) / 1e6
	return math.Round(math.Ceil(hours)*ratePerHour*100) / 100
}
