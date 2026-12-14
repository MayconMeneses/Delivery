package routing

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"time"
)

// MethodRoad identifica distância e tempo pelas vias do OpenStreetMap, sem trânsito.
const MethodRoad = "road_network"

const (
	// maxSnapM: distância máxima de um ponto até a via mais próxima. Além disso o mapa não
	// conhece o lugar, e a distância seria inventada.
	maxSnapM       = 2000
	osrmMaxReply   = 8 << 20
	reserveTimeout = 800 * time.Millisecond
)

// OSRM busca a matriz num servidor OSRM próprio (serviço interno). Usa o perfil de carro
// para todos; bicicleta e a pé usam a mesma distância, com a velocidade deles.
type OSRM struct {
	url    string
	client *http.Client
}

func NewOSRM(base string) (*OSRM, error) {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("endereço do OSRM inválido")
	}
	return &OSRM{url: u.JoinPath("/table/v1/driving").String(), client: internalClient()}, nil
}

type osrmWaypoint struct {
	Distance *float64 `json:"distance"` // metros até a via
}

type osrmTable struct {
	Code      string         `json:"code"`
	Durations [][]*float64   `json:"durations"`
	Distances [][]*float64   `json:"distances"`
	Sources   []osrmWaypoint `json:"sources"`
}

func (o *OSRM) Build(ctx context.Context, pts []Point, profiles []string) (Matrix, error) {
	t, err := o.table(ctx, pts)
	if err != nil {
		return Matrix{}, err
	}
	n := len(pts)
	if t.Code != "Ok" || len(t.Sources) != n || !square(t.Durations, n) || !square(t.Distances, n) {
		return Matrix{}, fmt.Errorf("OSRM: resposta inesperada (%s)", t.Code)
	}
	off := make([]float64, n)
	for i, s := range t.Sources {
		if s.Distance == nil || *s.Distance < 0 {
			return Matrix{}, fmt.Errorf("OSRM: ponto sem distância até a via")
		}
		off[i] = *s.Distance
	}
	if off[0] > maxSnapM {
		return Matrix{}, fmt.Errorf("OSRM: o ponto de saída está fora do mapa")
	}

	m := Matrix{Method: MethodRoad, DistanceM: grid(n), DurationS: map[string][][]int64{}}
	for _, p := range profiles {
		m.DurationS[p] = grid(n)
	}
	for i := range n {
		for j := range n {
			if i == j {
				continue
			}
			d, s := t.Distances[i][j], t.Durations[i][j]
			special := int64(0)
			switch {
			case off[i] > maxSnapM || off[j] > maxSnapM:
				special = Missing
			case d == nil || s == nil:
				special = Unreachable
			case *d < -roundingSlack || *s < -roundingSlack:
				return Matrix{}, fmt.Errorf("OSRM: medida negativa")
			}
			if special != 0 {
				m.DistanceM[i][j] = special
				for _, p := range profiles {
					m.DurationS[p][i][j] = special
				}
				continue
			}
			// Dois pontos no mesmo lugar da via: o OSRM pode devolver -1 por arredondamento.
			d, s = nonNegative(d), nonNegative(s)
			// Trecho fora da via (porta até a rua), nas duas pontas, pela estimativa comum.
			extra := (off[i] + off[j]) * detourFactor
			m.DistanceM[i][j] = int64(math.Round(*d + extra))
			for _, p := range profiles {
				m.DurationS[p][i][j] = roadSeconds(p, *d, *s, extra)
			}
		}
	}
	return m, nil
}

// roundingSlack é o quanto de negativo (metros ou segundos) se aceita como arredondamento.
const roundingSlack = 2

func nonNegative(v *float64) *float64 {
	if *v < 0 {
		z := 0.0
		return &z
	}
	return v
}

func roadSeconds(profile string, meters, carSeconds, extra float64) int64 {
	v, ok := speedKMH[profile]
	if !ok {
		v = speedKMH["other"]
	}
	if profile == "motorcycle" || profile == "car" {
		return int64(math.Ceil(carSeconds + extra/(v/3.6)))
	}
	return int64(math.Ceil((meters + extra) / (v / 3.6)))
}

func (o *OSRM) table(ctx context.Context, pts []Point) (t osrmTable, err error) {
	coords := make([][2]float64, len(pts))
	for i, p := range pts {
		coords[i] = [2]float64{p.Lng, p.Lat} // o OSRM usa longitude primeiro
	}
	// No corpo, e não no endereço: coordenada de cliente não vai parar em log de acesso.
	body, err := json.Marshal(map[string]any{"coordinates": coords, "annotations": []string{"duration", "distance"}, "generate_hints": false})
	if err != nil {
		return t, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.url, bytes.NewReader(body))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := o.client.Do(req)
	if err != nil {
		return t, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return t, fmt.Errorf("OSRM respondeu %d", res.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, osrmMaxReply)).Decode(&t); err != nil {
		return t, fmt.Errorf("resposta do OSRM: %w", err)
	}
	return t, nil
}

func square(m [][]*float64, n int) bool {
	if len(m) != n {
		return false
	}
	for _, row := range m {
		if len(row) != n {
			return false
		}
	}
	return true
}

// WithReserve tenta o fornecedor principal e, se ele falha ou demora, usa a reserva. O método
// que vai na matriz diz qual dos dois foi usado.
type WithReserve struct {
	Primary, Reserve MatrixProvider
	Log              *slog.Logger
}

func (w WithReserve) Build(ctx context.Context, pts []Point, profiles []string) (Matrix, error) {
	sub, cancel := context.WithTimeout(ctx, reserveTimeout)
	defer cancel()
	m, err := w.Primary.Build(sub, pts, profiles)
	if err == nil {
		return m, nil
	}
	if w.Log != nil {
		w.Log.Warn("distâncias pelas ruas indisponíveis; usando a estimativa", "err", err)
	}
	return w.Reserve.Build(ctx, pts, profiles)
}

// internalClient: serviços internos. Sem proxy nem redirecionamento, os dados (e o segredo do
// motor de rotas) só vão para o endereço configurado.
func internalClient() *http.Client {
	return &http.Client{
		Transport:     &http.Transport{MaxIdleConns: maxParallel, ResponseHeaderTimeout: 30 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
