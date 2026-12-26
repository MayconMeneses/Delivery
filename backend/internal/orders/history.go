package orders

import (
	"context"
	"encoding/base64"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

const (
	HistoryPageSize    = 25
	HistoryDefaultDays = 7
	MaxHistoryDays     = 366
	maxHistoryTerm     = 100
	minPhoneDigits     = 4
)

// HistoryItem é uma linha do histórico: o pedido como no painel, mais quando entrou e como terminou.
type HistoryItem struct {
	BoardItem
	CreatedAt     time.Time  `json:"created_at"`
	FinishedAt    *time.Time `json:"finished_at"`    // entregue, não realizada ou cancelado; nulo em andamento
	CancelReason  string     `json:"cancel_reason"`  // vazio quando não foi cancelado
	FailureReason string     `json:"failure_reason"` // vazio quando a entrega não falhou
}

type HistoryPage struct {
	From     string        `json:"from"`
	To       string        `json:"to"`
	Timezone string        `json:"timezone"`
	Total    int64         `json:"total"` // pedidos no período e na busca, em todas as páginas
	PageSize int           `json:"page_size"`
	Orders   []HistoryItem `json:"orders"`
	Next     string        `json:"next"` // marca da próxima página; vazia na última
}

// HistoryQuery já vem conferida por ParseHistory.
type HistoryQuery struct {
	from, to *time.Time
	term     searchTerm
	after    *cursor
}

// searchTerm separa o que foi digitado pelo que pode ser: nome, telefone ou código do pedido.
type searchTerm struct{ name, phone, code string }

type cursor struct {
	at time.Time
	id string
}

var (
	codeRE = regexp.MustCompile(`^(#[0-9a-f]{1,8}|[0-9a-f]{6,8})$`)
	uuidRE = regexp.MustCompile(`^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$`)
)

// ParseHistory confere o pedido de consulta. Sem as duas datas, valem os últimos dias até hoje.
func ParseHistory(from, to, term, page string) (HistoryQuery, error) {
	var q HistoryQuery
	var err error
	if (from == "") != (to == "") {
		return q, apperr.New(apperr.ErrInvalid, "informe as duas datas do período, ou nenhuma")
	}
	if from != "" {
		if q.from, err = parseDay(from); err != nil {
			return q, err
		}
		if q.to, err = parseDay(to); err != nil {
			return q, err
		}
		if q.to.Before(*q.from) || q.to.Sub(*q.from) > (MaxHistoryDays-1)*24*time.Hour {
			return q, apperr.New(apperr.ErrInvalid, "período de 1 a %d dias, com início antes do fim", MaxHistoryDays)
		}
	}
	if q.term, err = parseTerm(term); err != nil {
		return q, err
	}
	if page != "" {
		if q.after, err = parseCursor(page); err != nil {
			return q, err
		}
	}
	return q, nil
}

func parseDay(raw string) (*time.Time, error) {
	d, err := time.Parse("2006-01-02", raw)
	if err != nil || d.Year() < 2000 || d.Year() > 2100 {
		return nil, apperr.New(apperr.ErrInvalid, "data inválida: use AAAA-MM-DD")
	}
	return &d, nil
}

func parseTerm(raw string) (searchTerm, error) {
	raw = strings.TrimSpace(raw)
	if !utf8.ValidString(raw) || utf8.RuneCountInString(raw) > maxHistoryTerm {
		return searchTerm{}, apperr.New(apperr.ErrInvalid, "busca de até %d letras", maxHistoryTerm)
	}
	t := searchTerm{name: raw}
	if low := strings.ToLower(raw); codeRE.MatchString(low) {
		t.code = strings.TrimPrefix(low, "#")
	}
	// Telefone só quando não há letras: "João 2" não pode achar todo telefone com 2.
	if !strings.HasPrefix(raw, "#") && strings.IndexFunc(raw, unicode.IsLetter) < 0 {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, raw)
		// Com o código do Brasil na frente, vale o número sem ele: o cadastro costuma não ter.
		if len(digits) >= 12 {
			digits = strings.TrimPrefix(digits, "55")
		}
		if len(digits) >= minPhoneDigits {
			t.phone = digits
		}
	}
	return t, nil
}

// A marca leva a hora com microssegundos, como no banco: arredondar pularia ou repetiria pedidos.
func (c cursor) String() string {
	return base64.RawURLEncoding.EncodeToString([]byte(c.at.UTC().Format(time.RFC3339Nano) + "|" + c.id))
}

func parseCursor(raw string) (*cursor, error) {
	invalid := apperr.New(apperr.ErrInvalid, "página inválida: refaça a busca")
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return nil, invalid
	}
	at, id, ok := strings.Cut(string(b), "|")
	t, err := time.Parse(time.RFC3339Nano, at)
	if !ok || err != nil || t.Year() < 2000 || t.Year() > 2100 || !uuidRE.MatchString(id) {
		return nil, invalid
	}
	return &cursor{at: t, id: id}, nil
}

// historyWhere: $1 e $2 = limites do período; $3 = nome; $4 = telefone; $5 = código. Os três vazios = sem busca.
// strpos e left em vez de LIKE: o que foi digitado nunca vira curinga.
const historyWhere = `created_at >= $1 AND created_at < $2 AND ($3 = '' OR
	($5 <> '' AND left(id::text, length($5)) = $5) OR
	customer_id IN (SELECT c.id FROM app.customers c
	  WHERE strpos(public.unaccent('public.unaccent'::regdictionary, lower(c.name)),
	               public.unaccent('public.unaccent'::regdictionary, lower($3))) > 0
	     OR ($4 <> '' AND strpos(regexp_replace(c.phone, '\D', '', 'g'), $4) > 0)))`

// History devolve uma página dos pedidos criados no período (dias no fuso da loja), do mais novo ao mais antigo,
// em qualquer situação.
func History(ctx context.Context, tx pgx.Tx, q HistoryQuery) (HistoryPage, error) {
	p := HistoryPage{PageSize: HistoryPageSize, Orders: []HistoryItem{}}
	var from, to, lo, hi time.Time
	if err := tx.QueryRow(ctx, `
		WITH t AS (SELECT timezone AS tz FROM app.tenants WHERE id = app.current_tenant()),
		     b AS (SELECT tz, coalesce($2::date, (now() AT TIME ZONE tz)::date) AS l FROM t),
		     d AS (SELECT tz, l, coalesce($1::date, l - $3::int) AS f FROM b)
		SELECT tz, f, l, f::timestamp AT TIME ZONE tz, (l + 1)::timestamp AT TIME ZONE tz FROM d`,
		q.from, q.to, HistoryDefaultDays-1).Scan(&p.Timezone, &from, &to, &lo, &hi); err != nil {
		return HistoryPage{}, apperr.FromDB(err)
	}
	p.From, p.To = from.Format("2006-01-02"), to.Format("2006-01-02")
	args := []any{lo, hi, q.term.name, q.term.phone, q.term.code}
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM app.orders WHERE `+historyWhere, args...).Scan(&p.Total); err != nil {
		return HistoryPage{}, apperr.FromDB(err)
	}

	page := ""
	if q.after != nil {
		page = ` AND (created_at, id) < ($7, $8)`
	}
	args = append(args, HistoryPageSize+1)
	if q.after != nil {
		args = append(args, q.after.at, q.after.id)
	}
	rows, err := tx.Query(ctx, `
		SELECT o.*, `+boardCols+`,
		       CASE WHEN o.status IN ('delivered', 'delivery_failed') THEN d.finished_at ELSE o.ocancelled END,
		       CASE WHEN o.status = 'delivery_failed' THEN coalesce(d.failure_reason, '') ELSE '' END
		  FROM (SELECT `+cols+`, created_at AS ocreated, cancelled_at AS ocancelled, coalesce(cancel_reason, '') AS oreason
		          FROM app.orders
		         WHERE `+historyWhere+page+`
		         ORDER BY created_at DESC, id DESC
		         LIMIT $6) o
		  JOIN app.deliveries d ON d.order_id = o.id
		 ORDER BY o.ocreated DESC, o.id DESC`, args...)
	if err != nil {
		return HistoryPage{}, apperr.FromDB(err)
	}
	defer rows.Close()
	for rows.Next() {
		var h HistoryItem
		var cancelled *time.Time
		dest := append(h.Order.dest(), &h.CreatedAt, &cancelled, &h.CancelReason)
		dest = append(dest, h.BoardItem.deliveryDest()...)
		if err := rows.Scan(append(dest, &h.FinishedAt, &h.FailureReason)...); err != nil {
			return HistoryPage{}, apperr.FromDB(err)
		}
		p.Orders = append(p.Orders, h)
	}
	if err := rows.Err(); err != nil {
		return HistoryPage{}, apperr.FromDB(err)
	}
	rows.Close() // a conexão da transação só aceita a próxima consulta com esta encerrada
	if len(p.Orders) > HistoryPageSize {
		p.Orders = p.Orders[:HistoryPageSize]
		last := p.Orders[HistoryPageSize-1]
		p.Next = cursor{at: last.CreatedAt, id: last.ID}.String()
	}
	ids := make([]string, len(p.Orders))
	for i := range p.Orders {
		ids[i] = p.Orders[i].ID
	}
	contents, err := ListContents(ctx, tx, ids)
	if err != nil {
		return HistoryPage{}, err
	}
	for i := range p.Orders {
		p.Orders[i].Contents = contents[p.Orders[i].ID]
	}
	return p, nil
}
