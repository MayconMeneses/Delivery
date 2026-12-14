package routing

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func fakeOSRM(t *testing.T, h http.HandlerFunc) *OSRM {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	o, err := NewOSRM(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func reply(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }
}

var twoPoints = []Point{{-4.40, -40.90}, {-4.41, -40.91}}

func TestOSRMBuild(t *testing.T) {
	var body struct {
		Coordinates [][2]float64 `json:"coordinates"`
	}
	var path string
	o := fakeOSRM(t, func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.String()
		_ = json.NewDecoder(r.Body).Decode(&body)
		// Assimétrica; o segundo ponto fica a 100 m da via.
		reply(`{"code":"Ok","durations":[[0,60.4],[90,0]],"distances":[[0,1000],[1500,0]],"sources":[{"distance":0},{"distance":100}]}`)(w, r)
	})
	m, err := o.Build(context.Background(), twoPoints, []string{"motorcycle", "on_foot"})
	if err != nil {
		t.Fatal(err)
	}
	if body.Coordinates[0] != [2]float64{-40.90, -4.40} {
		t.Errorf("ordem das coordenadas: %v", body.Coordinates)
	}
	if strings.Contains(path, "40.9") {
		t.Error("coordenada no endereço")
	}
	// 1000 + 100×1,4 = 1140 m; moto: 60,4 s + 140 m a 25 km/h (20,16 s) → 81 s; a pé: 1140 m a 5 km/h → 821 s.
	if m.Method != MethodRoad || m.DistanceM[0][1] != 1140 || m.DistanceM[1][0] != 1640 ||
		m.DurationS["motorcycle"][0][1] != 81 || m.DurationS["on_foot"][0][1] != 821 || m.DistanceM[0][0] != 0 {
		t.Errorf("%+v", m)
	}
}

func TestOSRMSpecialValues(t *testing.T) {
	three := append([]Point{}, append(twoPoints, Point{10, 10})...)
	o := fakeOSRM(t, reply(`{"code":"Ok","durations":[[0,null,5],[1,0,5],[5,5,0]],"distances":[[0,null,5],[1,0,5],[5,5,0]],
		"sources":[{"distance":0},{"distance":0},{"distance":999999}]}`))
	m, err := o.Build(context.Background(), three, []string{"car"})
	if err != nil {
		t.Fatal(err)
	}
	if m.DistanceM[0][1] != Unreachable || m.DurationS["car"][0][1] != Unreachable {
		t.Error("sem caminho virou medida")
	}
	if m.DistanceM[0][2] != Missing || m.DistanceM[2][1] != Missing || m.DistanceM[2][2] != 0 {
		t.Error("ponto fora do mapa virou medida")
	}
	if m.DistanceM[1][0] != 1 {
		t.Error("trecho bom se perdeu")
	}
}

// Dois pontos no mesmo lugar da via: o OSRM real devolveu distância -1 (medido em Croatá).
func TestOSRMRoundingToZero(t *testing.T) {
	o := fakeOSRM(t, reply(`{"code":"Ok","durations":[[0,0],[-1,0]],"distances":[[0,-1],[-1,0]],"sources":[{"distance":0},{"distance":0}]}`))
	m, err := o.Build(context.Background(), twoPoints, []string{"car"})
	if err != nil {
		t.Fatal(err)
	}
	if m.DistanceM[0][1] != 0 || m.DistanceM[1][0] != 0 || m.DurationS["car"][1][0] != 0 {
		t.Errorf("arredondamento não virou zero: %v %v", m.DistanceM, m.DurationS["car"])
	}
}

func TestOSRMRejectsBadReplies(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"500":                     func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) },
		"redireciona":             func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/x", 302) },
		"não é JSON":              reply("<html>"),
		"código de erro":          reply(`{"code":"NoTable"}`),
		"linha faltando":          reply(`{"code":"Ok","durations":[[0,1]],"distances":[[0,1],[1,0]],"sources":[{"distance":0},{"distance":0}]}`),
		"coluna faltando":         reply(`{"code":"Ok","durations":[[0,1],[1]],"distances":[[0,1],[1,0]],"sources":[{"distance":0},{"distance":0}]}`),
		"sem distâncias":          reply(`{"code":"Ok","durations":[[0,1],[1,0]],"sources":[{"distance":0},{"distance":0}]}`),
		"sem distância até a via": reply(`{"code":"Ok","durations":[[0,1],[1,0]],"distances":[[0,1],[1,0]],"sources":[{},{}]}`),
		"medida negativa":         reply(`{"code":"Ok","durations":[[0,-3],[1,0]],"distances":[[0,1],[1,0]],"sources":[{"distance":0},{"distance":0}]}`),
		"saída fora do mapa":      reply(`{"code":"Ok","durations":[[0,1],[1,0]],"distances":[[0,1],[1,0]],"sources":[{"distance":5000},{"distance":0}]}`),
	} {
		t.Run(name, func(t *testing.T) {
			o := fakeOSRM(t, h)
			if _, err := o.Build(context.Background(), twoPoints, []string{"car"}); err == nil {
				t.Fatal("aceitou")
			}
			m, err := WithReserve{Primary: o, Reserve: StraightLine{}}.Build(context.Background(), twoPoints, []string{"car"})
			if err != nil || m.Method != MethodStraightLine {
				t.Fatalf("reserva: %v %s", err, m.Method)
			}
		})
	}
	for _, u := range []string{"", "localhost:5001", "ftp://x"} {
		if _, err := NewOSRM(u); err == nil {
			t.Errorf("aceitou %q", u)
		}
	}
}

type slowMatrix struct{}

func (slowMatrix) Build(ctx context.Context, _ []Point, _ []string) (Matrix, error) {
	<-ctx.Done()
	return Matrix{}, errors.New("demorou")
}

// Matriz lenta não pode consumir o orçamento: sobra tempo para calcular a rota.
func TestSlowMatrixStillPlans(t *testing.T) {
	pl := NewPlanner()
	pl.Matrix = WithReserve{Primary: slowMatrix{}, Reserve: StraightLine{}}
	p := problemWith(2, 6, 5, 1)
	start := time.Now()
	s, err := pl.Run(context.Background(), "t", &p)
	if err != nil || s.Status != SolverFeasible || p.Matrix.Method != MethodStraightLine {
		t.Fatalf("%v %s %s", err, s.Status, p.Matrix.Method)
	}
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatal("esperou demais pela matriz")
	}
}

// Servidor OSRM de verdade, com o mapa do Nordeste (DELIVERY_TEST_OSRM_URL).
func TestRealOSRM(t *testing.T) {
	base := os.Getenv("DELIVERY_TEST_OSRM_URL")
	if base == "" {
		t.Skip("DELIVERY_TEST_OSRM_URL não definida")
	}
	o, err := NewOSRM(base)
	if err != nil {
		t.Fatal(err)
	}
	// Sede de Croatá e um ponto em São Paulo, fora do mapa.
	pts := []Point{{-4.4130, -40.9070}, {-4.4080, -40.9060}, {-4.4150, -40.8980}, {-23.55, -46.63}}
	m, err := o.Build(context.Background(), pts, []string{"motorcycle", "bicycle"})
	if err != nil {
		t.Fatal(err)
	}
	if d := m.DistanceM[0][1]; d < 560 || d > 2500 {
		t.Errorf("distância implausível: %d", d)
	}
	if s := m.DurationS["motorcycle"][0][1]; s < 30 || s > 600 {
		t.Errorf("tempo implausível: %d", s)
	}
	if m.DistanceM[0][3] != Missing {
		t.Errorf("ponto fora do mapa: %d", m.DistanceM[0][3])
	}
	p := problemWith(maxCouriers, maxJobs, defaultStops, 3)
	pts = []Point{p.Origin}
	for _, j := range p.Jobs {
		pts = append(pts, j.Location)
	}
	for i := range maxCouriers { // um ponto de partida por entregador na rua
		pts = append(pts, Point{-4.40 + float64(i)*0.001, -40.90})
	}
	start := time.Now()
	if _, err := o.Build(context.Background(), pts, []string{"motorcycle"}); err != nil {
		t.Fatalf("tamanho máximo: %v", err)
	}
	t.Logf("%d pontos em %v", len(pts), time.Since(start))
}
