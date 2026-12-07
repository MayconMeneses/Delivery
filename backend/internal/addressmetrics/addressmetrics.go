// Package addressmetrics mede a qualidade dos endereços do tenant (seção 13: "meça
// acerto sem intervenção, erros observados, correções, resultados ausentes ... por
// região"). Só contagens e distâncias: nenhum nome, telefone ou texto digitado sai daqui.
//
// O que cada número é (e o que não é):
//   - endereços por origem: lai = escolhido numa sugestão da base, sem digitar à mão;
//     manual = digitado; correction = veio de uma correção privada; provider = fornecedor.
//   - endereços por precisão: point (ponto na porta), street (centro da rua),
//     locality (centro do bairro/distrito), unknown (sem localização).
//   - erro observado: distância, em metros, entre a localização que o endereço tinha e o
//     ponto que o entregador salvou na porta, medida quando a loja aceitou o ponto.
//     Mediana e percentil 90. Não é um "percentual de confiança".
package addressmetrics

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

const (
	DefaultDays = 30
	MaxDays     = 365
	maxCities   = 20
)

type BySource struct {
	Manual     int64 `json:"manual"`
	LAI        int64 `json:"lai"`
	Correction int64 `json:"correction"`
	Provider   int64 `json:"provider"`
}

type ByPrecision struct {
	Point    int64 `json:"point"`
	Street   int64 `json:"street"`
	Locality int64 `json:"locality"`
	Unknown  int64 `json:"unknown"`
}

type Addresses struct {
	Total       int64       `json:"total"`
	BySource    BySource    `json:"by_source"`
	ByPrecision ByPrecision `json:"by_precision"`
}

type City struct {
	City        string      `json:"city"`
	State       string      `json:"state"`
	Total       int64       `json:"total"`
	ByPrecision ByPrecision `json:"by_precision"`
}

type Observations struct {
	Pending  int64 `json:"pending"`
	Accepted int64 `json:"accepted"`
	Rejected int64 `json:"rejected"`
	// Aceitos em endereço que já tinha localização (há erro medido) e sem localização antes.
	AcceptedWithPrevious    int64    `json:"accepted_with_previous"`
	AcceptedWithoutPrevious int64    `json:"accepted_without_previous"`
	ErrorMedianM            *float64 `json:"error_median_m"`
	ErrorP90M               *float64 `json:"error_p90_m"`
}

type Report struct {
	Days         int          `json:"days"`
	Since        time.Time    `json:"since"`
	Addresses    Addresses    `json:"addresses"`
	Cities       []City       `json:"cities"`
	Observations Observations `json:"observations"`
	Corrections  int64        `json:"corrections"`
}

// ParseDays valida o período pedido (vazio = DefaultDays).
func ParseDays(n int, given bool) (int, error) {
	if !given {
		return DefaultDays, nil
	}
	if n < 1 || n > MaxDays {
		return 0, apperr.New(apperr.ErrInvalid, "período deve ter de 1 a %d dias", MaxDays)
	}
	return n, nil
}

func addPrecision(p *ByPrecision, precision string, n int64) {
	switch precision {
	case "point":
		p.Point += n
	case "street":
		p.Street += n
	case "locality":
		p.Locality += n
	default:
		p.Unknown += n
	}
}

// Build calcula o relatório dos últimos `days` dias para o tenant da transação (RLS).
func Build(ctx context.Context, tx pgx.Tx, days int) (Report, error) {
	r := Report{Days: days, Cities: []City{}}
	if err := tx.QueryRow(ctx, `SELECT now() - make_interval(days => $1)`, days).Scan(&r.Since); err != nil {
		return Report{}, apperr.FromDB(err)
	}

	rows, err := tx.Query(ctx, `
		SELECT source, precision, count(*)
		  FROM app.customer_addresses
		 WHERE archived_at IS NULL AND created_at >= $1
		 GROUP BY source, precision`, r.Since)
	if err != nil {
		return Report{}, apperr.FromDB(err)
	}
	for rows.Next() {
		var source, precision string
		var n int64
		if err := rows.Scan(&source, &precision, &n); err != nil {
			rows.Close()
			return Report{}, apperr.FromDB(err)
		}
		a := &r.Addresses
		a.Total += n
		switch source {
		case "lai":
			a.BySource.LAI += n
		case "correction":
			a.BySource.Correction += n
		case "provider":
			a.BySource.Provider += n
		default:
			a.BySource.Manual += n
		}
		addPrecision(&a.ByPrecision, precision, n)
	}
	if err := rows.Err(); err != nil {
		return Report{}, apperr.FromDB(err)
	}

	rows, err = tx.Query(ctx, `
		SELECT min(btrim(city)), upper(btrim(state)), count(*),
		       count(*) FILTER (WHERE precision = 'point'),
		       count(*) FILTER (WHERE precision = 'street'),
		       count(*) FILTER (WHERE precision = 'locality'),
		       count(*) FILTER (WHERE precision NOT IN ('point', 'street', 'locality'))
		  FROM app.customer_addresses
		 WHERE archived_at IS NULL AND created_at >= $1
		 GROUP BY lower(btrim(city)), upper(btrim(state))
		 ORDER BY count(*) DESC, lower(btrim(city))
		 LIMIT $2`, r.Since, maxCities)
	if err != nil {
		return Report{}, apperr.FromDB(err)
	}
	for rows.Next() {
		var c City
		p := &c.ByPrecision
		if err := rows.Scan(&c.City, &c.State, &c.Total, &p.Point, &p.Street, &p.Locality, &p.Unknown); err != nil {
			rows.Close()
			return Report{}, apperr.FromDB(err)
		}
		r.Cities = append(r.Cities, c)
	}
	if err := rows.Err(); err != nil {
		return Report{}, apperr.FromDB(err)
	}

	o := &r.Observations
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE status = 'pending'),
		       count(*) FILTER (WHERE status = 'accepted'),
		       count(*) FILTER (WHERE status = 'rejected'),
		       count(*) FILTER (WHERE status = 'accepted' AND prev_distance_m IS NOT NULL),
		       count(*) FILTER (WHERE status = 'accepted' AND prev_distance_m IS NULL),
		       percentile_cont(0.5) WITHIN GROUP (ORDER BY prev_distance_m)
		         FILTER (WHERE status = 'accepted' AND prev_distance_m IS NOT NULL),
		       percentile_cont(0.9) WITHIN GROUP (ORDER BY prev_distance_m)
		         FILTER (WHERE status = 'accepted' AND prev_distance_m IS NOT NULL)
		  FROM app.address_observations
		 WHERE observed_at >= $1`, r.Since).Scan(
		&o.Pending, &o.Accepted, &o.Rejected, &o.AcceptedWithPrevious, &o.AcceptedWithoutPrevious,
		&o.ErrorMedianM, &o.ErrorP90M); err != nil {
		return Report{}, apperr.FromDB(err)
	}

	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM app.lai_corrections
		 WHERE retired_at IS NULL AND created_at >= $1`, r.Since).Scan(&r.Corrections); err != nil {
		return Report{}, apperr.FromDB(err)
	}
	return r, nil
}
