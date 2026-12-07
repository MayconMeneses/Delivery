package scenarios

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/addressmetrics"
	"github.com/delivery/backend/internal/observations"
	"github.com/delivery/backend/internal/platform/db"
)

func TestHTTPAddressMetrics(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "metricas")
	other := newFixture(t, "metricas-outro")
	srv := newAPI(t, nil)

	owner := newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login do dono")
	courier := newClient(t, srv)
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login do entregador")

	expect(t, courier.do("GET", "/api/v1/address-metrics", nil, "", nil), 403, "entregador não vê métricas")
	expect(t, owner.do("GET", "/api/v1/address-metrics?days=0", nil, "", nil), 422, "período zero")
	expect(t, owner.do("GET", "/api/v1/address-metrics?days=366", nil, "", nil), 422, "período longo demais")
	expect(t, owner.do("GET", "/api/v1/address-metrics?days=abc", nil, "", nil), 422, "período inválido")

	get := func(c *client, label string) addressmetrics.Report {
		t.Helper()
		r := c.do("GET", "/api/v1/address-metrics?days=7", nil, "", nil)
		expect(t, r, 200, label)
		var rep addressmetrics.Report
		r.json(t, &rep)
		return rep
	}
	rep := get(owner, "métricas iniciais")
	if rep.Days != 7 || rep.Addresses.Total != 1 || rep.Addresses.BySource.Manual != 1 ||
		len(rep.Cities) != 1 || rep.Cities[0].City != "São Paulo" || rep.Cities[0].Total != 1 {
		t.Fatalf("métricas iniciais: %+v", rep)
	}
	if rep.Observations.Accepted != 0 || rep.Observations.ErrorMedianM != nil {
		t.Fatalf("sem pontos ainda: %+v", rep.Observations)
	}

	// Ponto da porta a ~15 m da localização cadastrada, aceito pela loja.
	d := inTransit(t, f)
	o, err := record(f, f.courierUA, d.ID, observations.Input{Lat: -23.55061, Lng: -46.63342, AccuracyM: 8})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) error {
		_, err := observations.Review(ctx, tx, f.ownerID, o.ID, observations.ReviewInput{Decision: "accept", ExpectedVersion: o.Version})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	rep = get(owner, "métricas depois do aceite")
	ob := rep.Observations
	if ob.Accepted != 1 || ob.AcceptedWithPrevious != 1 || ob.AcceptedWithoutPrevious != 0 || ob.Pending != 0 {
		t.Fatalf("contagem de pontos: %+v", ob)
	}
	if ob.ErrorMedianM == nil || *ob.ErrorMedianM < 10 || *ob.ErrorMedianM > 20 {
		t.Fatalf("erro observado deveria ser ~15 m: %v", ob.ErrorMedianM)
	}
	if rep.Addresses.ByPrecision.Point != 1 {
		t.Fatalf("endereço aceito deveria contar como ponto: %+v", rep.Addresses.ByPrecision)
	}

	// Outro estabelecimento não enxerga nada disso.
	otherOwner := newClient(t, srv)
	expect(t, otherOwner.login(other.ownerEmail, testPassword), 200, "login do outro dono")
	rep = get(otherOwner, "métricas do outro tenant")
	if rep.Addresses.Total != 1 || rep.Observations.Accepted != 0 || rep.Observations.ErrorMedianM != nil {
		t.Fatalf("vazamento entre tenants: %+v", rep)
	}
}
