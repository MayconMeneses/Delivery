package scenarios

import (
	"testing"

	"github.com/delivery/backend/internal/observations"
)

func TestHTTPDeliveryPointReview(t *testing.T) {
	f := newFixture(t, "http-obs")
	d := inTransit(t, f)
	srv := newAPI(t, nil)

	courier := newClient(t, srv)
	expect(t, courier.login(f.courierEmailA, testPassword), 200, "login do entregador")
	owner := newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login do dono")

	point := map[string]any{"lat": -23.55061, "lng": -46.63342, "accuracy_m": 9.5}
	expect(t, courier.do("POST", "/api/v1/deliveries/"+d.ID+"/location", point, "", nil), 400, "sem Idempotency-Key")
	expect(t, courier.do("POST", "/api/v1/deliveries/"+d.ID+"/location",
		map[string]any{"lat": -23.5, "lng": -46.6, "accuracy_m": 5000}, "loc-http-bad", nil), 422, "GPS impreciso")
	r := courier.do("POST", "/api/v1/deliveries/"+d.ID+"/location", point, "loc-http-0001", nil)
	expect(t, r, 201, "registrar ponto")
	again := courier.do("POST", "/api/v1/deliveries/"+d.ID+"/location", point, "loc-http-0001", nil)
	expect(t, again, 201, "reenvio do mesmo toque")
	if again.h.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("reenvio deveria ser idempotente")
	}
	expect(t, courier.do("POST", "/api/v1/deliveries/"+d.ID+"/location", point, "loc-http-0002", nil), 409, "segundo ponto")

	expect(t, courier.do("GET", "/api/v1/address-observations", nil, "", nil), 403, "entregador não revisa")
	r = owner.do("GET", "/api/v1/address-observations", nil, "", nil)
	expect(t, r, 200, "listar pendentes")
	var list []observations.Pending
	r.json(t, &list)
	if len(list) != 1 || list[0].CustomerName == "" || list[0].DistanceM == nil {
		t.Fatalf("pendências: %+v", list)
	}

	r = owner.do("POST", "/api/v1/address-observations/"+list[0].ID+"/review",
		map[string]any{"decision": "accept", "expected_version": 1}, "review-http-0001", nil)
	expect(t, r, 200, "aceitar ponto")
	var res struct {
		Observation observations.Observation `json:"observation"`
		Address     struct {
			Precision         string   `json:"precision"`
			LocationAccuracyM *float64 `json:"location_accuracy_m"`
		} `json:"address"`
	}
	r.json(t, &res)
	if res.Observation.Status != "accepted" || res.Address.Precision != "point" || res.Address.LocationAccuracyM == nil {
		t.Fatalf("resultado da revisão: %+v", res)
	}
	r = owner.do("GET", "/api/v1/address-observations", nil, "", nil)
	expect(t, r, 200, "listar depois")
	r.json(t, &list)
	if len(list) != 0 {
		t.Fatalf("ponto revisado continua pendente: %+v", list)
	}
}
