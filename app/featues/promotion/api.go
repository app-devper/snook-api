package promotion

import (
	"errors"
	"net/http"
	"snook/app/core/errcode"
	"snook/app/data/entities"
	"snook/app/domain"
	"snook/app/domain/request"
	"snook/middlewares"
	"time"

	"github.com/app-devper/um-api/sessionclient"
	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

func ApplyPromotionAPI(route *gin.RouterGroup, repository *domain.Repository) {
	r := route.Group("promotions")

	r.GET("", middlewares.RequireSession(repository.Auth), func(ctx *gin.Context) {
		promos, err := repository.Promotion.GetPromotions()
		if err != nil {
			errcode.Abort(ctx, http.StatusInternalServerError, errcode.PM_INTERNAL_001, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, promos)
	})

	r.GET("/active", middlewares.RequireSession(repository.Auth), func(ctx *gin.Context) {
		tableType := ctx.Query("tableType")
		promos, err := repository.Promotion.GetActivePromotions(tableType)
		if err != nil {
			errcode.Abort(ctx, http.StatusInternalServerError, errcode.PM_INTERNAL_001, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, promos)
	})

	r.GET("/:promotionId", middlewares.RequireSession(repository.Auth), func(ctx *gin.Context) {
		id, err := primitive.ObjectIDFromHex(ctx.Param("promotionId"))
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_001, "invalid promotionId")
			return
		}
		promo, err := repository.Promotion.GetPromotionById(id)
		if err != nil {
			errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_002, err.Error())
			return
		}
		ctx.JSON(http.StatusOK, promo)
	})

	r.POST("", middlewares.RequireSession(repository.Auth),
		repository.Auth.AtLeast(sessionclient.RoleAdmin), func(ctx *gin.Context) {
			var req request.Promotion
			if err := ctx.ShouldBindJSON(&req); err != nil {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_001, err.Error())
				return
			}
			startDate, endDate, err := parsePromotionDates(req.StartDate, req.EndDate)
			if err != nil {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_001, err.Error())
				return
			}
			status := req.Status
			if status == "" {
				status = "ACTIVE"
			}
			promo := entities.Promotion{
				Name: req.Name, Description: req.Description, Type: req.Type,
				PlayHours: req.PlayHours, FreeHours: req.FreeHours,
				DiscountPct: req.DiscountPct, DiscountAmt: req.DiscountAmt,
				TableTypes: req.TableTypes, StartDate: startDate, EndDate: endDate,
				Status: status, CreatedBy: ctx.GetString("UserId"),
			}
			result, err := repository.Promotion.CreatePromotion(promo)
			if err != nil {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_002, err.Error())
				return
			}
			ctx.JSON(http.StatusCreated, result)
		})

	r.PUT("/:promotionId", middlewares.RequireSession(repository.Auth),
		repository.Auth.AtLeast(sessionclient.RoleAdmin), func(ctx *gin.Context) {
			id, err := primitive.ObjectIDFromHex(ctx.Param("promotionId"))
			if err != nil {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_001, "invalid promotionId")
				return
			}
			var req request.Promotion
			if err := ctx.ShouldBindJSON(&req); err != nil {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_001, err.Error())
				return
			}
			startDate, endDate, err := parsePromotionDates(req.StartDate, req.EndDate)
			if err != nil {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_001, err.Error())
				return
			}
			promo := entities.Promotion{
				Name: req.Name, Description: req.Description, Type: req.Type,
				PlayHours: req.PlayHours, FreeHours: req.FreeHours,
				DiscountPct: req.DiscountPct, DiscountAmt: req.DiscountAmt,
				TableTypes: req.TableTypes, StartDate: startDate, EndDate: endDate,
				Status: req.Status, UpdatedBy: ctx.GetString("UserId"),
			}
			if err := repository.Promotion.UpdatePromotionById(id, promo); err != nil {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_002, err.Error())
				return
			}
			ctx.JSON(http.StatusOK, gin.H{"message": "success"})
		})

	r.DELETE("/:promotionId", middlewares.RequireSession(repository.Auth),
		repository.Auth.AtLeast(sessionclient.RoleAdmin), func(ctx *gin.Context) {
			id, err := primitive.ObjectIDFromHex(ctx.Param("promotionId"))
			if err != nil {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_001, "invalid promotionId")
				return
			}
			if err := repository.Promotion.DeletePromotionById(id); err != nil {
				errcode.Abort(ctx, http.StatusBadRequest, errcode.PM_BAD_REQUEST_002, err.Error())
				return
			}
			ctx.JSON(http.StatusOK, gin.H{"message": "success"})
		})
}

const promotionDateLayout = "2006-01-02"

// parsePromotionDates reads a Promotion's first and last day, YYYY-MM-DD,
// stored as midnight UTC of each date (see entities.PromotionDay).
func parsePromotionDates(start, end string) (time.Time, time.Time, error) {
	startDate, err := time.Parse(promotionDateLayout, start)
	if err != nil {
		return time.Time{}, time.Time{}, errors.New("startDate must be YYYY-MM-DD")
	}
	endDate, err := time.Parse(promotionDateLayout, end)
	if err != nil {
		return time.Time{}, time.Time{}, errors.New("endDate must be YYYY-MM-DD")
	}
	if endDate.Before(startDate) {
		return time.Time{}, time.Time{}, errors.New("endDate must not be before startDate")
	}
	return startDate, endDate, nil
}
