package scenarios

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/observations"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/db"
)

// inTransit leva a entrega da fixture até "em rota" com o entregador A.
func inTransit(t *testing.T, f fixture) deliveries.Delivery {
	t.Helper()
	ctx := context.Background()
	var d deliveries.Delivery
	steps := []struct {
		scope db.Scope
		fn    func(tx pgx.Tx) error
	}{
		{f.dispatcher, func(tx pgx.Tx) (err error) {
			d, err = deliveries.Assign(ctx, tx, f.ownerID, f.order.DeliveryID, f.courierA.ID, 1)
			return
		}},
		{f.dispatcher, func(tx pgx.Tx) error {
			_, err := orders.Advance(ctx, tx, f.ownerID, f.order.ID, orders.StatusReady, f.order.Version)
			return err
		}},
		{f.asUser(f.courierUA), func(tx pgx.Tx) (err error) {
			d, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version)
			return
		}},
		{f.asUser(f.courierUA), func(tx pgx.Tx) (err error) {
			d, err = deliveries.Depart(ctx, tx, f.courierUA, d.ID, d.Version)
			return
		}},
	}
	for i, s := range steps {
		if err := db.InTenant(ctx, appPool, s.scope, s.fn); err != nil {
			t.Fatalf("passo %d até em rota: %v", i, err)
		}
	}
	return d
}

func record(f fixture, userID, deliveryID string, in observations.Input) (observations.Observation, error) {
	var o observations.Observation
	err := db.InTenant(context.Background(), appPool, f.asUser(userID), func(tx pgx.Tx) error {
		var e error
		o, e = observations.Record(context.Background(), tx, userID, deliveryID, in)
		return e
	})
	return o, err
}

func TestCourierRecordsDeliveryPoint(t *testing.T) {
	f := newFixture(t, "obs")
	ctx := context.Background()
	door := observations.Input{Lat: -23.55061, Lng: -46.63342, AccuracyM: 8}

	// Antes da atribuição a entrega não é do entregador: aparece como inexistente.
	if _, err := record(f, f.courierUA, f.order.DeliveryID, door); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("ponto em entrega não atribuída: %v", err)
	}
	// Atribuída mas ainda não em rota: conflito.
	h := newFixture(t, "obs-atribuida")
	if err := db.InTenant(ctx, appPool, h.dispatcher, func(tx pgx.Tx) error {
		_, err := deliveries.Assign(ctx, tx, h.ownerID, h.order.DeliveryID, h.courierA.ID, 1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := record(h, h.courierUA, h.order.DeliveryID, door); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("ponto antes de sair para a rota deveria ser conflito: %v", err)
	}
	d := inTransit(t, f)

	if _, err := record(f, f.courierUB, d.ID, door); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("outro entregador não pode registrar ponto desta entrega: %v", err)
	}
	if _, err := record(f, f.ownerID, d.ID, door); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("quem não é o entregador da entrega não registra ponto: %v", err)
	}
	for name, bad := range map[string]observations.Input{
		"GPS impreciso":    {Lat: door.Lat, Lng: door.Lng, AccuracyM: 1500},
		"sem precisão":     {Lat: door.Lat, Lng: door.Lng},
		"fora do planeta":  {Lat: 91, Lng: door.Lng, AccuracyM: 5},
		"longitude errada": {Lat: door.Lat, Lng: 181, AccuracyM: 5},
	} {
		if _, err := record(f, f.courierUA, d.ID, bad); !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("%s: esperava recusa, veio %v", name, err)
		}
	}

	o, err := record(f, f.courierUA, d.ID, door)
	if err != nil {
		t.Fatalf("registrar ponto em rota: %v", err)
	}
	if o.Status != "pending" || o.Lat != door.Lat || o.Lng != door.Lng || o.AccuracyM != 8 || o.AddressID != f.address.ID {
		t.Fatalf("ponto gravado errado (eixo trocado?): %+v", o)
	}
	if _, err := record(f, f.courierUA, d.ID, door); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("segundo ponto na mesma entrega deveria ser conflito: %v", err)
	}

	// Concluir a entrega não depende do ponto.
	if err := db.InTenant(ctx, appPool, f.asUser(f.courierUA), func(tx pgx.Tx) error {
		_, err := deliveries.Complete(ctx, tx, f.courierUA, d.ID, d.Version)
		return err
	}); err != nil {
		t.Fatalf("concluir entrega: %v", err)
	}

	// Outro tenant não vê o ponto.
	g := newFixture(t, "obs-outro")
	err = db.InTenant(ctx, appPool, g.dispatcher, func(tx pgx.Tx) error {
		list, err := observations.ListPending(ctx, tx, 50)
		for _, p := range list {
			if p.ID == o.ID {
				t.Errorf("ponto do tenant A visível no tenant B")
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// Revisão: pendente aparece com a distância até o ponto atual do endereço.
	var pending []observations.Pending
	if err := db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) (e error) {
		pending, e = observations.ListPending(ctx, tx, 50)
		return
	}); err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].ID != o.ID || pending[0].DistanceM == nil || *pending[0].DistanceM < 5 || *pending[0].DistanceM > 30 {
		t.Fatalf("pendência/distância inesperada: %+v", pending)
	}

	review := func(in observations.ReviewInput) (observations.ReviewResult, error) {
		var r observations.ReviewResult
		err := db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) (e error) {
			r, e = observations.Review(ctx, tx, f.ownerID, o.ID, in)
			return
		})
		return r, err
	}
	if _, err := review(observations.ReviewInput{Decision: "talvez", ExpectedVersion: 1}); !errors.Is(err, apperr.ErrInvalid) {
		t.Fatalf("decisão inválida: %v", err)
	}
	if _, err := review(observations.ReviewInput{Decision: "accept", ExpectedVersion: 7}); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("versão antiga: %v", err)
	}
	res, err := review(observations.ReviewInput{Decision: "accept", Note: "conferido com o cliente", ExpectedVersion: 1})
	if err != nil {
		t.Fatalf("aceitar: %v", err)
	}
	a := res.Address
	if res.Observation.Status != "accepted" || a == nil || *a.Lat != door.Lat || *a.Lng != door.Lng ||
		a.Precision != "point" || a.Quality != "approximate" || a.LocationAccuracyM == nil || *a.LocationAccuracyM != 8 {
		t.Fatalf("aceite não atualizou o endereço como esperado: %+v / %+v", res.Observation, a)
	}
	if _, err := review(observations.ReviewInput{Decision: "reject", ExpectedVersion: 2}); !errors.Is(err, apperr.ErrConflict) {
		t.Fatalf("revisar de novo deveria ser conflito: %v", err)
	}

	// Pedido antigo mantém o snapshot; editar o endereço sem mudar o ponto mantém a precisão do GPS.
	if err := db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) error {
		ord, err := orders.Get(ctx, tx, f.order.ID)
		if err != nil {
			return err
		}
		if *ord.Address.Lat != -23.55052 {
			t.Errorf("snapshot do pedido mudou: %+v", ord.Address)
		}
		in := customers.AddressInput{Street: a.Street, Number: a.Number, City: a.City, State: a.State,
			Reference: "portão cinza", Lat: a.Lat, Lng: a.Lng, Source: a.Source, SourceRef: a.SourceRef}
		u, err := customers.UpdateAddress(ctx, tx, f.ownerID, a.ID, a.Version, in)
		if err != nil {
			return err
		}
		if u.LocationAccuracyM == nil {
			t.Errorf("editar só a referência apagou a precisão do GPS")
		}
		lat := -23.6
		in.Lat = &lat
		u, err = customers.UpdateAddress(ctx, tx, f.ownerID, a.ID, u.Version, in)
		if err != nil {
			return err
		}
		if u.LocationAccuracyM != nil {
			t.Errorf("mudar o ponto deveria apagar a precisão do GPS antigo: %v", *u.LocationAccuracyM)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
