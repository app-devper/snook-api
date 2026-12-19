package table_order

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"snook/app/data/entities"
	"snook/app/data/repositories"
	"snook/app/domain"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

type sessions struct {
	repositories.ITableSession
	status string
}

func (s sessions) GetTableSessionById(primitive.ObjectID) (entities.TableSession, error) {
	return entities.TableSession{Status: s.status}, nil
}

type menu struct {
	repositories.IMenuItem
	stockChanges []int
}

func (m *menu) GetMenuItemById(primitive.ObjectID) (entities.MenuItem, error) {
	return entities.MenuItem{Name: "Cola", Price: 20, Quantity: 10}, nil
}

func (m *menu) UpdateMenuItemQuantity(_ primitive.ObjectID, quantity int) error {
	m.stockChanges = append(m.stockChanges, quantity)
	return nil
}

type orders struct {
	repositories.ITableOrder
	created []entities.TableOrder
	deleted int
}

func (o *orders) GetTableOrderById(primitive.ObjectID) (entities.TableOrder, error) {
	return entities.TableOrder{Quantity: 2}, nil
}

func (o *orders) DeleteTableOrder(primitive.ObjectID) error {
	o.deleted++
	return nil
}

func (o *orders) CreateTableOrder(order entities.TableOrder) (entities.TableOrder, error) {
	o.created = append(o.created, order)
	return order, nil
}

func order(status, body string) (*httptest.ResponseRecorder, *menu, *orders) {
	gin.SetMode(gin.TestMode)
	m, o := &menu{}, &orders{}
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	createOrder(&domain.Repository{TableSession: sessions{status: status}, MenuItem: m, TableOrder: o})(ctx)
	return w, m, o
}

func line(quantity, discount string) string {
	return `{"sessionId":"` + primitive.NewObjectID().Hex() + `","menuItemId":"` + primitive.NewObjectID().Hex() + `","quantity":` + quantity + `,"discount":` + discount + `}`
}

func TestAnOrderTakesItsQuantityFromStock(t *testing.T) {
	w, m, o := order("ACTIVE", line("2", "5"))

	if w.Code != http.StatusCreated || len(o.created) != 1 || o.created[0].Total != 35 {
		t.Fatalf("expected 201 and a total of 35, got %d %s", w.Code, w.Body.String())
	}
	if len(m.stockChanges) != 1 || m.stockChanges[0] != -2 {
		t.Fatalf("expected stock to go down by 2, got %v", m.stockChanges)
	}
}

func TestAnOrderRefusesANegativeQuantityOrDiscount(t *testing.T) {
	for _, body := range []string{line("-3", "0"), line("1", "-10")} {
		w, m, o := order("ACTIVE", body)
		if w.Code != http.StatusBadRequest || len(o.created) != 0 || len(m.stockChanges) != 0 {
			t.Fatalf("%s: expected 400 with stock untouched, got %d %v", body, w.Code, m.stockChanges)
		}
	}
}

func TestAnOrderNeedsAnOpenSession(t *testing.T) {
	w, m, o := order("CLOSED", line("1", "0"))

	if w.Code != http.StatusBadRequest || len(o.created) != 0 || len(m.stockChanges) != 0 {
		t.Fatalf("expected 400 for a closed Session, got %d %s", w.Code, w.Body.String())
	}
}

func TestAnOrderOfAClosedSessionCannotBeTakenBack(t *testing.T) {
	gin.SetMode(gin.TestMode)
	m, o := &menu{}, &orders{}
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodDelete, "/orders/x", nil)
	ctx.Params = gin.Params{{Key: "orderId", Value: primitive.NewObjectID().Hex()}}

	deleteOrder(&domain.Repository{TableSession: sessions{status: "CLOSED"}, MenuItem: m, TableOrder: o})(ctx)

	if w.Code != http.StatusBadRequest || o.deleted != 0 || len(m.stockChanges) != 0 {
		t.Fatalf("expected 400 with the Bill and stock untouched, got %d %s", w.Code, w.Body.String())
	}
}
