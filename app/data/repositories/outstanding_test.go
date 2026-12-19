package repositories

import (
	"errors"
	"testing"

	"snook/app/data/entities"

	"go.mongodb.org/mongo-driver/bson/primitive"
)

type paymentsFake struct {
	IPayment
	saved   int
	deleted int
}

func (p *paymentsFake) CreatePayment(payment entities.Payment) (entities.Payment, error) {
	p.saved++
	payment.Id = primitive.NewObjectID()
	return payment, nil
}

func (p *paymentsFake) DeletePayment(primitive.ObjectID) error {
	p.deleted++
	return nil
}

type tabsFake struct {
	ICreditor
	err error
}

func (t tabsFake) CreateCreditor(c entities.Creditor) (entities.Creditor, error) { return c, t.err }

func TestAnOutstandingPaymentIsTakenBackWhenItsTabCannotBeSaved(t *testing.T) {
	payments := &paymentsFake{}

	_, err := RecordOutstanding(payments, tabsFake{err: errors.New("mongo down")}, entities.Payment{Amount: 300}, "Somchai")

	if err == nil || payments.saved != 1 || payments.deleted != 1 {
		t.Fatalf("expected an error and the payment taken back, got err=%v saved=%d deleted=%d", err, payments.saved, payments.deleted)
	}
}
