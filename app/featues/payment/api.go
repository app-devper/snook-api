package payment

import (
	"net/http"
	"snook/app/core/errcode"
	"snook/app/data/entities"
	"snook/app/data/repositories"
	"snook/app/domain"
	"snook/app/domain/request"
	"snook/middlewares"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func ApplyPaymentAPI(route *gin.RouterGroup, repository *domain.Repository) {
	r := route.Group("payments")

	r.GET("/session/:sessionId", middlewares.RequireSession(repository.Auth), func(ctx *gin.Context) {
		sessionId, err := primitive.ObjectIDFromHex(ctx.Param("sessionId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PY_BAD_REQUEST_001, "invalid sessionId")
			return
		}
		payments, err := repository.Payment.GetPaymentsBySessionId(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusInternalServerError, errcode.PY_INTERNAL_001, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, payments)
	})

	r.GET("", middlewares.RequireSession(repository.Auth), func(ctx *gin.Context) {
		startDate := ctx.DefaultQuery("startDate", time.Now().Format("2006-01-02"))
		endDate := ctx.DefaultQuery("endDate", time.Now().Format("2006-01-02"))
		start, _ := time.Parse("2006-01-02", startDate)
		end, _ := time.Parse("2006-01-02", endDate)
		end = end.Add(24*time.Hour - time.Nanosecond)
		payments, err := repository.Payment.GetPaymentsByDateRange(start, end)
		if err != nil {
			errcode.Abort(ctx, http.StatusInternalServerError, errcode.PY_INTERNAL_001, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, payments)
	})

	r.POST("", middlewares.RequireSession(repository.Auth), createPayment(repository))

	r.DELETE("/:paymentId", middlewares.RequireSession(repository.Auth), func(ctx *gin.Context) {
		id, err := primitive.ObjectIDFromHex(ctx.Param("paymentId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PY_BAD_REQUEST_001, "invalid paymentId")
			return
		}
		if err := repository.Payment.DeletePayment(id); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PY_BAD_REQUEST_002, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, gin.H{"message": "success"})
	})
}

func createPayment(repository *domain.Repository) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		var req request.Payment
		if err := ctx.ShouldBindJSON(&req); err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PY_BAD_REQUEST_001, err.Error())
			return
		}
		sessionId, err := primitive.ObjectIDFromHex(req.SessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PY_BAD_REQUEST_001, "invalid sessionId")
			return
		}
		if req.Amount <= 0 {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PY_BAD_REQUEST_001, "amount must be more than zero")
			return
		}
		session, err := repository.TableSession.GetTableSessionById(sessionId)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PY_BAD_REQUEST_002, "session not found")
			return
		}
		if session.Status == "CLOSED" {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PY_BAD_REQUEST_002, "session already closed")
			return
		}
		userId := ctx.GetString("UserId")
		payment := entities.Payment{
			SessionId: sessionId, Type: req.Type, Amount: req.Amount,
			Note: req.Note, CreatedBy: userId,
		}
		var result entities.Payment
		if req.Type == entities.PaymentOutstanding {
			customer := strings.TrimSpace(req.Note)
			if customer == "" {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PY_BAD_REQUEST_001, "customer name is required for an outstanding payment")
				return
			}
			result, err = repositories.RecordOutstanding(repository.Payment, repository.Creditor, payment, customer)
		} else {
			result, err = repository.Payment.CreatePayment(payment)
		}
		if err != nil {
			errcode.Abort(ctx, http.StatusInternalServerError, errcode.PY_INTERNAL_001, "failed to record the payment: "+err.Error())
			return
		}
		ctx.JSON(http.StatusCreated, result)
	}
}
