// Package tracking guarda e mostra a posição do entregador (decisão D-09 de 2026-12-18).
//
// Regras que valem no servidor, não só no aparelho:
//   - só se aceita posição de quem tem entrega a caminho (in_transit): da saída até a
//     última conclusão. Fora disso, 409;
//   - o entregador é sempre o do usuário logado (nunca vem no corpo);
//   - o despachante vê só a última posição de quem está a caminho agora; quando a última
//     entrega termina, o entregador sai do mapa;
//   - o entregador vê o próprio trajeto (direito de acesso, LGPD art. 18);
//   - a hora que vale é a do servidor (received_at); trajeto apagado após 30 dias.
package tracking

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

const (
	// MinGap: posições mais próximas que isto são ignoradas (o aparelho manda a cada 30 s
	// ou 100 m; isto só protege contra envio em rajada).
	MinGap = 10 * time.Second
	// FreshFor: posição mais velha que isto não é tratada como atual (mapa esmaece; o
	// replanejamento volta para a partida estimada).
	FreshFor = 2 * time.Minute
	// RetentionDays: trajeto guardado por este prazo (a política do banco usa o mesmo número).
	RetentionDays = 30
	// Intervalo do aparelho (provisório, D-09): o que vier primeiro.
	SendEverySeconds = 30
	SendEveryMeters  = 100
)

type Input struct {
	Lat       float64    `json:"lat"`
	Lng       float64    `json:"lng"`
	AccuracyM float64    `json:"accuracy_m"`
	DeviceAt  *time.Time `json:"device_at,omitempty"`
}

type Result struct {
	Stored bool `json:"stored"` // false: chegou cedo demais depois da anterior (ignorada)
}

// Record grava a posição do entregador do usuário logado, se ele tiver entrega a caminho.
func Record(ctx context.Context, tx pgx.Tx, userID string, in Input) (Result, error) {
	if in.Lat < -90 || in.Lat > 90 || in.Lng < -180 || in.Lng > 180 || (in.Lat == 0 && in.Lng == 0) {
		return Result{}, apperr.New(apperr.ErrInvalid, "coordenadas inválidas")
	}
	if !(in.AccuracyM > 0) || in.AccuracyM > 5000 {
		return Result{}, apperr.New(apperr.ErrInvalid, "precisão inválida")
	}
	// Trava o entregador (primeiro na ordem de travas): envios simultâneos não furam o intervalo.
	var courierID string
	err := tx.QueryRow(ctx, `SELECT id::text FROM app.couriers WHERE user_id = $1 FOR UPDATE`, userID).Scan(&courierID)
	if err != nil {
		return Result{}, apperr.FromDB(err)
	}
	var onTheWay, tooSoon bool
	err = tx.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM app.deliveries WHERE courier_id = $1 AND status = 'in_transit'),
		       EXISTS (SELECT 1 FROM app.courier_positions WHERE courier_id = $1 AND received_at > now() - make_interval(secs => $2))`,
		courierID, MinGap.Seconds()).Scan(&onTheWay, &tooSoon)
	if err != nil {
		return Result{}, apperr.FromDB(err)
	}
	if !onTheWay {
		return Result{}, apperr.New(apperr.ErrConflict, "posição só é enviada com entrega a caminho")
	}
	if tooSoon {
		return Result{Stored: false}, nil
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO app.courier_positions (courier_id, location, accuracy_m, device_at)
		VALUES ($1, public.ST_SetSRID(public.ST_MakePoint($3, $2), 4326)::public.geography, $4, $5)`,
		courierID, in.Lat, in.Lng, in.AccuracyM, in.DeviceAt)
	if err != nil {
		return Result{}, apperr.FromDB(err)
	}
	return Result{Stored: true}, nil
}

// Live é um entregador com entrega a caminho agora, e a última posição dele (se houver).
type Live struct {
	CourierID  string     `json:"courier_id"`
	Name       string     `json:"name"`
	InTransit  int        `json:"in_transit"` // entregas a caminho
	Lat        *float64   `json:"lat"`
	Lng        *float64   `json:"lng"`
	AccuracyM  *float64   `json:"accuracy_m"`
	ReceivedAt *time.Time `json:"received_at"`
	AgeSeconds *int64     `json:"age_seconds"` // calculada pelo servidor
	Fresh      bool       `json:"fresh"`       // recebida há menos de 2 min
}

// LiveAll lista quem está a caminho agora. Quem não está a caminho não aparece, mesmo que
// tenha posição antiga guardada. A posição mostrada é só desta viagem (recebida depois da
// primeira coleta do que ele leva agora): a de uma viagem anterior nunca aparece como dele agora.
func LiveAll(ctx context.Context, tx pgx.Tx) ([]Live, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.id::text, c.name, t.n,
		       public.ST_Y(p.location::public.geometry), public.ST_X(p.location::public.geometry),
		       p.accuracy_m, p.received_at, extract(epoch FROM now() - p.received_at)::bigint,
		       coalesce(p.received_at > now() - make_interval(secs => $1), false)
		  FROM (SELECT courier_id, count(*) FILTER (WHERE status = 'in_transit')::int AS n, min(picked_up_at) AS loaded_at
		          FROM app.deliveries WHERE status IN ('picked_up', 'in_transit') GROUP BY courier_id) t
		  JOIN app.couriers c ON c.id = t.courier_id
		  LEFT JOIN LATERAL (
		    SELECT location, accuracy_m::float8 AS accuracy_m, received_at FROM app.courier_positions
		     WHERE courier_id = c.id AND received_at >= t.loaded_at ORDER BY received_at DESC LIMIT 1) p ON true
		 WHERE t.n > 0
		 ORDER BY c.name, c.id`, FreshFor.Seconds())
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Live{}
	for rows.Next() {
		var l Live
		if err := rows.Scan(&l.CourierID, &l.Name, &l.InTransit, &l.Lat, &l.Lng, &l.AccuracyM, &l.ReceivedAt, &l.AgeSeconds, &l.Fresh); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, l)
	}
	return out, apperr.FromDB(rows.Err())
}

// Point é um ponto do trajeto do próprio entregador.
type Point struct {
	Lat        float64    `json:"lat"`
	Lng        float64    `json:"lng"`
	AccuracyM  float64    `json:"accuracy_m"`
	ReceivedAt time.Time  `json:"received_at"`
	DeviceAt   *time.Time `json:"device_at"`
}

type History struct {
	Date          string  `json:"date"`
	Timezone      string  `json:"timezone"`
	RetentionDays int     `json:"retention_days"`
	Points        []Point `json:"points"`
}

// Mine devolve o trajeto do entregador do usuário logado num dia (fuso da loja; nil = hoje).
func Mine(ctx context.Context, tx pgx.Tx, userID string, date *time.Time) (History, error) {
	var courierID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM app.couriers WHERE user_id = $1`, userID).Scan(&courierID); err != nil {
		return History{}, apperr.FromDB(err)
	}
	h := History{RetentionDays: RetentionDays, Points: []Point{}}
	var day time.Time
	rows, err := tx.Query(ctx, `
		WITH t AS (SELECT timezone AS tz FROM app.tenants WHERE id = app.current_tenant()),
		     b AS (SELECT tz, coalesce($2::date, (now() AT TIME ZONE tz)::date) AS day FROM t),
		     r AS (SELECT tz, day, (day::timestamp AT TIME ZONE tz) AS lo, ((day + 1)::timestamp AT TIME ZONE tz) AS hi FROM b)
		SELECT r.tz, r.day, public.ST_Y(p.location::public.geometry), public.ST_X(p.location::public.geometry),
		       p.accuracy_m::float8, p.received_at, p.device_at
		  FROM r LEFT JOIN app.courier_positions p
		    ON p.courier_id = $1 AND p.received_at >= r.lo AND p.received_at < r.hi
		 ORDER BY p.received_at LIMIT 5000`, courierID, date)
	if err != nil {
		return History{}, apperr.FromDB(err)
	}
	defer rows.Close()
	for rows.Next() {
		var lat, lng, acc *float64
		var at *time.Time
		var dev *time.Time
		if err := rows.Scan(&h.Timezone, &day, &lat, &lng, &acc, &at, &dev); err != nil {
			return History{}, apperr.FromDB(err)
		}
		if lat != nil && at != nil {
			h.Points = append(h.Points, Point{Lat: *lat, Lng: *lng, AccuracyM: *acc, ReceivedAt: *at, DeviceAt: dev})
		}
	}
	h.Date = day.Format("2006-01-02")
	return h, apperr.FromDB(rows.Err())
}

// PurgeExpired apaga o trajeto com mais de 30 dias (papel migrator; a política confere o prazo).
func PurgeExpired(ctx context.Context, tx pgx.Tx) (map[string]int64, error) {
	if _, err := tx.Exec(ctx, `SELECT set_config('app.position_purge', 'on', true)`); err != nil {
		return nil, apperr.FromDB(err)
	}
	rows, err := tx.Query(ctx, `
		WITH gone AS (
			DELETE FROM app.courier_positions WHERE received_at < now() - make_interval(days => $1)
			RETURNING tenant_id)
		SELECT tenant_id::text, count(*) FROM gone GROUP BY tenant_id`, RetentionDays)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var tenant string
		var n int64
		if err := rows.Scan(&tenant, &n); err != nil {
			return nil, apperr.FromDB(err)
		}
		out[tenant] = n
	}
	return out, apperr.FromDB(rows.Err())
}
