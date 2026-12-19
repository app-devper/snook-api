package usecase

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"snook/app/data/entities"
	"snook/app/data/repositories"

	"github.com/gin-gonic/gin"
	"go.mongodb.org/mongo-driver/bson/primitive"
)

type sessionStub struct {
	repositories.ITableSession
	session entities.TableSession
	updated []entities.TableSession
}

func (s *sessionStub) GetTableSessionById(primitive.ObjectID) (entities.TableSession, error) {
	return s.session, nil
}

func (s *sessionStub) UpdateTableSession(_ primitive.ObjectID, session entities.TableSession) error {
	s.updated = append(s.updated, session)
	return nil
}

type tableStub struct {
	repositories.ITable
	table    entities.Table
	statuses map[primitive.ObjectID]string
}

func (s *tableStub) GetTableById(primitive.ObjectID) (entities.Table, error) { return s.table, nil }

func (s *tableStub) UpdateTableStatus(id primitive.ObjectID, status string) error {
	if s.statuses == nil {
		s.statuses = map[primitive.ObjectID]string{}
	}
	s.statuses[id] = status
	return nil
}

type orderStub struct {
	repositories.ITableOrder
	orders []entities.TableOrder
	err    error
}

func (s orderStub) GetOrdersBySessionId(primitive.ObjectID) ([]entities.TableOrder, error) {
	return s.orders, s.err
}

type paymentStub struct {
	repositories.IPayment
	payments []entities.Payment
	err      error
	created  []entities.Payment
	deleted  int
}

func (s *paymentStub) GetPaymentsBySessionId(primitive.ObjectID) ([]entities.Payment, error) {
	return s.payments, s.err
}

func (s *paymentStub) CreatePayment(p entities.Payment) (entities.Payment, error) {
	s.created = append(s.created, p)
	return p, nil
}

func (s *paymentStub) DeletePayment(primitive.ObjectID) error {
	s.deleted++
	return nil
}

func serve(handler gin.HandlerFunc, method, path, sessionId, body string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	ctx.Params = gin.Params{{Key: "sessionId", Value: sessionId}}
	handler(ctx)
	return w
}

func closeSession(session entities.TableSession, orders orderStub, payments *paymentStub) (*httptest.ResponseRecorder, *sessionStub, *paymentStub) {
	sessions := &sessionStub{session: session}
	handler := CloseTable(sessions, &tableStub{}, orders, payments, &creditorStub{}, nil)
	w := serve(handler, http.MethodPost, "/close", primitive.NewObjectID().Hex(), `{}`)
	return w, sessions, payments
}

// Paused minutes are not charged (glossary): closing a Session that is still
// Paused must not charge the pause that is under way.
func TestCloseWhilePausedDoesNotChargeTheCurrentPause(t *testing.T) {
	pausedAt := time.Now().Add(-90 * time.Minute)
	session := entities.TableSession{
		Status: "PAUSED", RatePerHour: 100,
		StartTime: time.Now().Add(-120 * time.Minute), PausedAt: &pausedAt,
	}

	w, sessions, _ := closeSession(session, orderStub{}, &paymentStub{})

	if w.Code != http.StatusOK || len(sessions.updated) != 1 {
		t.Fatalf("expected 200 and the Session saved, got %d %s", w.Code, w.Body.String())
	}
	closed := sessions.updated[0]
	if closed.DurationMins < 29 || closed.DurationMins > 31 {
		t.Fatalf("expected about 30 played minutes, got %v", closed.DurationMins)
	}
	if closed.TableCharge != 100 {
		t.Fatalf("expected one hour charged (100), got %v", closed.TableCharge)
	}
}

func TestCloseRefusesWhenOrdersCannotBeRead(t *testing.T) {
	session := entities.TableSession{Status: "ACTIVE", RatePerHour: 100, StartTime: time.Now().Add(-30 * time.Minute)}

	w, sessions, payments := closeSession(session, orderStub{err: errors.New("mongo down")}, &paymentStub{})

	assertRefusedWithoutSideEffects(t, w, sessions, payments)
}

func TestCloseRefusesWhenPaymentsCannotBeRead(t *testing.T) {
	session := entities.TableSession{Status: "ACTIVE", RatePerHour: 100, StartTime: time.Now().Add(-30 * time.Minute)}

	w, sessions, payments := closeSession(session, orderStub{}, &paymentStub{err: errors.New("mongo down")})

	assertRefusedWithoutSideEffects(t, w, sessions, payments)
}

func assertRefusedWithoutSideEffects(t *testing.T, w *httptest.ResponseRecorder, sessions *sessionStub, payments *paymentStub) {
	t.Helper()
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "TS-500-001") {
		t.Fatalf("expected 500 TS-500-001, got %d %s", w.Code, w.Body.String())
	}
	if len(payments.created) != 0 || len(sessions.updated) != 0 {
		t.Fatalf("nothing may be written: %d payments, %d session updates", len(payments.created), len(sessions.updated))
	}
}

func TestMoveRefusesAClosedSession(t *testing.T) {
	oldTable := primitive.NewObjectID()
	sessions := &sessionStub{session: entities.TableSession{Status: "CLOSED", TableId: oldTable}}
	tables := &tableStub{table: entities.Table{Status: "AVAILABLE", Name: "T2"}}
	body := `{"newTableId":"` + primitive.NewObjectID().Hex() + `"}`

	w := serve(TransferTable(sessions, tables), http.MethodPost, "/transfer", primitive.NewObjectID().Hex(), body)

	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d %s", w.Code, w.Body.String())
	}
	if len(sessions.updated) != 0 || len(tables.statuses) != 0 {
		t.Fatalf("nothing may be written: %d session updates, table statuses %v", len(sessions.updated), tables.statuses)
	}
}

type promotionStub struct {
	repositories.IPromotion
	promotion entities.Promotion
}

func (s promotionStub) GetPromotionById(primitive.ObjectID) (entities.Promotion, error) {
	return s.promotion, nil
}

// The discount shown when a Promotion is applied must be the one Close will
// give: a percentage of the same Table Charge, one-hour minimum included.
func TestApplyPercentPromotionUsesTheOneHourMinimum(t *testing.T) {
	sessions := &sessionStub{session: entities.TableSession{Status: "ACTIVE", RatePerHour: 100, StartTime: time.Now()}}
	today := entities.PromotionDay(time.Now())
	promos := promotionStub{promotion: entities.Promotion{Name: "10%", Type: "DISCOUNT_PCT", DiscountPct: 10, Status: "ACTIVE", StartDate: today, EndDate: today}}
	body := `{"promotionId":"` + primitive.NewObjectID().Hex() + `"}`

	w := serve(ApplyPromotionToSession(sessions, promos), http.MethodPost, "/promotion", primitive.NewObjectID().Hex(), body)

	if w.Code != http.StatusOK || len(sessions.updated) != 1 {
		t.Fatalf("expected 200 and the Session saved, got %d %s", w.Code, w.Body.String())
	}
	if got := sessions.updated[0].PromotionDiscount; got != 10 {
		t.Fatalf("expected 10%% of the one-hour minimum (10), got %v", got)
	}
}

type creditorStub struct {
	repositories.ICreditor
	created []entities.Creditor
	err     error
}

func (s *creditorStub) CreateCreditor(c entities.Creditor) (entities.Creditor, error) {
	if s.err != nil {
		return entities.Creditor{}, s.err
	}
	s.created = append(s.created, c)
	return c, nil
}

func closeLeavingUnpaid(body string, tabs *creditorStub) (*httptest.ResponseRecorder, *sessionStub, *paymentStub) {
	sessions := &sessionStub{session: entities.TableSession{Status: "ACTIVE", RatePerHour: 100, StartTime: time.Now().Add(-60 * time.Minute)}}
	payments := &paymentStub{}
	w := serve(CloseTable(sessions, &tableStub{}, orderStub{}, payments, tabs, nil), http.MethodPost, "/close", primitive.NewObjectID().Hex(), body)
	return w, sessions, payments
}

func TestCloseLeavingTheRestUnpaidOpensATabForIt(t *testing.T) {
	tabs := &creditorStub{}

	w, sessions, payments := closeLeavingUnpaid(`{"paymentType":"OUTSTANDING","paymentNote":"Somchai"}`, tabs)

	if w.Code != http.StatusOK || len(sessions.updated) != 1 {
		t.Fatalf("expected 200 and the Session closed, got %d %s", w.Code, w.Body.String())
	}
	if len(tabs.created) != 1 || len(payments.created) != 1 {
		t.Fatalf("expected one Tab and one payment, got %d and %d", len(tabs.created), len(payments.created))
	}
	tab, paid := tabs.created[0], payments.created[0]
	if tab.CustomerName != "Somchai" || tab.Amount != paid.Amount || tab.Remaining != paid.Amount || tab.Status != "PENDING" || paid.Amount <= 0 {
		t.Fatalf("the Tab does not match the unpaid rest: %+v for %+v", tab, paid)
	}
}

func TestCloseRefusesATabWithoutACustomerName(t *testing.T) {
	tabs := &creditorStub{}

	w, sessions, payments := closeLeavingUnpaid(`{"paymentType":"OUTSTANDING","paymentNote":"  "}`, tabs)

	if w.Code != http.StatusBadRequest || len(sessions.updated) != 0 || len(payments.created) != 0 || len(tabs.created) != 0 {
		t.Fatalf("expected 400 and nothing recorded, got %d %s", w.Code, w.Body.String())
	}
}

func TestCloseKeepsTheSessionOpenWhenItsTabCannotBeSaved(t *testing.T) {
	tabs := &creditorStub{err: errors.New("mongo down")}

	w, sessions, payments := closeLeavingUnpaid(`{"paymentType":"OUTSTANDING","paymentNote":"Somchai"}`, tabs)

	if w.Code != http.StatusInternalServerError || len(sessions.updated) != 0 || len(payments.created) != payments.deleted {
		t.Fatalf("expected 500 with the Session open and no payment left, got %d %s", w.Code, w.Body.String())
	}
}

func applyPromotion(promo entities.Promotion) (*httptest.ResponseRecorder, *sessionStub) {
	sessions := &sessionStub{session: entities.TableSession{Status: "ACTIVE", RatePerHour: 100, StartTime: time.Now(), TableType: "Pool"}}
	body := `{"promotionId":"` + primitive.NewObjectID().Hex() + `"}`
	w := serve(ApplyPromotionToSession(sessions, promotionStub{promotion: promo}), http.MethodPost, "/promotion", primitive.NewObjectID().Hex(), body)
	return w, sessions
}

func TestApplyRefusesAPromotionThatHasEnded(t *testing.T) {
	yesterday := entities.PromotionDay(time.Now()).AddDate(0, 0, -1)

	w, sessions := applyPromotion(entities.Promotion{Type: "DISCOUNT_AMT", DiscountAmt: 50, Status: "ACTIVE", StartDate: yesterday, EndDate: yesterday})

	if w.Code != http.StatusBadRequest || len(sessions.updated) != 0 {
		t.Fatalf("expected 400 and no discount, got %d %s", w.Code, w.Body.String())
	}
}

func TestApplyRefusesAPromotionForAnotherTableType(t *testing.T) {
	today := entities.PromotionDay(time.Now())

	w, sessions := applyPromotion(entities.Promotion{Type: "DISCOUNT_AMT", DiscountAmt: 50, Status: "ACTIVE", StartDate: today, EndDate: today, TableTypes: []string{"Snooker"}})

	if w.Code != http.StatusBadRequest || len(sessions.updated) != 0 {
		t.Fatalf("expected 400 and no discount, got %d %s", w.Code, w.Body.String())
	}
}
