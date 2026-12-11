package routing

import (
	"context"
	"math"
)

// MatrixProvider calcula distâncias e tempos. O estimador abaixo não usa rede; um
// fornecedor de rotas reais entra por esta mesma interface (custo e termos: decisão do dono).
type MatrixProvider interface {
	Build(ctx context.Context, points []Point, profiles []string) (Matrix, error)
}

// MethodStraightLine identifica a estimativa: NÃO é distância de rua.
const MethodStraightLine = "straight_line_estimate"

// Valores provisórios (D-04 em aberto): calibrar com entregas reais.
const detourFactor = 1.4 // rua ≈ linha reta × 1,4

var speedKMH = map[string]float64{"motorcycle": 25, "car": 25, "bicycle": 12, "on_foot": 5, "other": 15}

// StraightLine estima por linha reta (haversine) e velocidade média do veículo.
type StraightLine struct{}

func (StraightLine) Build(_ context.Context, pts []Point, profiles []string) (Matrix, error) {
	n := len(pts)
	m := Matrix{Method: MethodStraightLine, DistanceM: grid(n), DurationS: map[string][][]int64{}}
	for i := range pts {
		for j := range pts {
			m.DistanceM[i][j] = int64(math.Round(haversineM(pts[i], pts[j]) * detourFactor))
		}
	}
	for _, p := range profiles {
		v, ok := speedKMH[p]
		if !ok {
			v = speedKMH["other"]
		}
		g := grid(n)
		for i := range pts {
			for j := range pts {
				g[i][j] = int64(math.Ceil(float64(m.DistanceM[i][j]) / (v / 3.6)))
			}
		}
		m.DurationS[p] = g
	}
	return m, nil
}

func grid(n int) [][]int64 {
	g := make([][]int64, n)
	for i := range g {
		g[i] = make([]int64, n)
	}
	return g
}

func haversineM(a, b Point) float64 {
	const radius, rad = 6371008.8, math.Pi / 180
	dLat, dLng := (b.Lat-a.Lat)*rad, (b.Lng-a.Lng)*rad
	h := math.Pow(math.Sin(dLat/2), 2) + math.Cos(a.Lat*rad)*math.Cos(b.Lat*rad)*math.Pow(math.Sin(dLng/2), 2)
	return 2 * radius * math.Asin(math.Min(1, math.Sqrt(h)))
}
