package payment

import (
	"errors"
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
	err    error
	status string
}

func (s sessions) GetTableSessionById(primitive.ObjectID) (entities.TableSession, error) {
	status := s.status
	if status == "" {
		status = "ACTIVE"
	}
	return entities.TableSession{Status: status}, s.err
}

type payments struct {
	repositories.IPayment
	created []entities.Payment
	deleted int
}

func (s *payments) DeletePayment(primitive.ObjectID) error {
	s.deleted++
	return nil
}

func (s *payments) CreatePayment(p entities.Payment) (entities.Payment, error) {
	s.created = append(s.created, p)
	return p, nil
}

type tabs struct {
	repositories.ICreditor
	created []entities.Creditor
	err     error
}

func (s *tabs) CreateCreditor(c entities.Creditor) (entities.Creditor, error) {
	if s.err != nil {
		return entities.Creditor{}, s.err
	}
	s.created = append(s.created, c)
	return c, nil
}

func post(repo *domain.Repository, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/payments", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	createPayment(repo)(ctx)
	return w
}

func outstanding(note string) string {
	return `{"sessionId":"` + primitive.NewObjectID().Hex() + `","type":"OUTSTANDING","amount":250,"note":"` + note + `"}`
}

func TestAnOutstandingPaymentOpensItsTab(t *testing.T) {
	p, c := &payments{}, &tabs{}

	w := post(&domain.Repository{TableSession: sessions{}, Payment: p, Creditor: c}, outstanding("Somchai"))

	if w.Code != http.StatusCreated || len(p.created) != 1 || len(c.created) != 1 {
		t.Fatalf("expected 201 with one payment and one Tab, got %d %s", w.Code, w.Body.String())
	}
	if c.created[0].Amount != 250 || c.created[0].CustomerName != "Somchai" {
		t.Fatalf("unexpected Tab %+v", c.created[0])
	}
}

func TestAnOutstandingPaymentIsNotRecordedWhenItsTabCannotBeSaved(t *testing.T) {
	p := &payments{}

	w := post(&domain.Repository{TableSession: sessions{}, Payment: p, Creditor: &tabs{err: errors.New("mongo down")}}, outstanding("Somchai"))

	if w.Code != http.StatusInternalServerError || len(p.created) != p.deleted {
		t.Fatalf("expected 500 and no payment left, got %d %s", w.Code, w.Body.String())
	}
}

func TestAnOutstandingPaymentNeedsACustomerName(t *testing.T) {
	p, c := &payments{}, &tabs{}

	w := post(&domain.Repository{TableSession: sessions{}, Payment: p, Creditor: c}, outstanding(" "))

	if w.Code != http.StatusBadRequest || len(p.created) != 0 || len(c.created) != 0 {
		t.Fatalf("expected 400 and nothing recorded, got %d %s", w.Code, w.Body.String())
	}
}

func TestAPaymentForAnUnknownSessionIsRefused(t *testing.T) {
	p := &payments{}
	repo := &domain.Repository{TableSession: sessions{err: errors.New("no documents")}, Payment: p, Creditor: &tabs{}}

	w := post(repo, `{"sessionId":"`+primitive.NewObjectID().Hex()+`","type":"CASH","amount":100}`)
	bad := post(repo, `{"sessionId":"not-an-id","type":"CASH","amount":100}`)

	if w.Code != http.StatusBadRequest || bad.Code != http.StatusBadRequest || len(p.created) != 0 {
		t.Fatalf("expected 400 twice and no payment, got %d and %d", w.Code, bad.Code)
	}
}

func TestAPaymentNeedsAPositiveAmountAndAnOpenSession(t *testing.T) {
	p := &payments{}
	open := &domain.Repository{TableSession: sessions{}, Payment: p, Creditor: &tabs{}}
	closed := &domain.Repository{TableSession: sessions{status: "CLOSED"}, Payment: p, Creditor: &tabs{}}
	id := primitive.NewObjectID().Hex()

	negative := post(open, `{"sessionId":"`+id+`","type":"CASH","amount":-500}`)
	late := post(closed, `{"sessionId":"`+id+`","type":"CASH","amount":100}`)

	if negative.Code != http.StatusBadRequest || late.Code != http.StatusBadRequest || len(p.created) != 0 {
		t.Fatalf("expected 400 twice and no payment, got %d and %d", negative.Code, late.Code)
	}
}
