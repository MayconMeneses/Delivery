// Package lai é a Local Address Intelligence inicial (seção 13 da diretriz).
//
// Ordem da busca: correções privadas do estabelecimento, depois a base global
// (logradouros, localidades e apelidos). Um provedor externo só entra quando a base
// interna não tem resultado forte, e é chamado FORA da transação do banco.
//
// Qualidade é categórica. Critério documentado de "forte": similaridade de palavras
// (pg_trgm word_similarity) >= StrongThreshold depois da normalização app.lai_norm.
// Não existe percentual de confiança exposto ao usuário.
//
// A similaridade vale nos dois sentidos: o texto digitado dentro do nome conhecido
// ("flores" -> "Rua das Flores") e o nome conhecido dentro do texto digitado
// ("betania croata" -> "Betânia"). O segundo sentido não usa o índice trigram;
// com a base de um município isso é aceitável, mas precisa de revisão quando crescer.
package lai

import (
	"context"
	"regexp"
	"sort"
	"strings"

	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/jackc/pgx/v5"
)

// StrongThreshold separa resultado forte de fraco (ver comentário do pacote).
const StrongThreshold = 0.8

// Precisão espacial do ponto da sugestão.
const (
	PrecisionPoint    = "point"    // marcado por uma pessoa do estabelecimento
	PrecisionStreet   = "street"   // algum ponto da rua, não a porta
	PrecisionLocality = "locality" // bairro/comunidade/localidade
)

// Suggestion é uma opção para a pessoa escolher. Nunca é aplicada sozinha.
type Suggestion struct {
	Kind       string   `json:"kind"`     // street | locality | correction | provider
	Ref        string   `json:"ref"`      // "street:<id>", "locality:<id>", "correction:<id>"
	Label      string   `json:"label"`    // texto para exibir
	Street     string   `json:"street"`   // vazio para localidade
	District   string   `json:"district"` // bairro/comunidade
	City       string   `json:"city"`     // sempre preenchida
	State      string   `json:"state"`    // UF
	PostalCode string   `json:"postal_code"`
	Lat        *float64 `json:"lat"`
	Lng        *float64 `json:"lng"`
	Precision  string   `json:"precision"`
	Source     string   `json:"source"`      // lai | correction | provider
	Strength   string   `json:"strength"`    // strong | weak
	MatchedVia string   `json:"matched_via"` // apelido que casou, se houver
	score      float64
	sim        float64
}

// Query é uma busca já validada.
type Query struct {
	Text       string // sem o número da porta
	NumberHint string // número digitado no fim do texto, se houver
	CityID     string // opcional
	Limit      int
}

var trailingNumber = regexp.MustCompile(`^(.*?)[\s,]+(?:n[ºo°]?\.?\s*)?(\d{1,6}[a-zA-Z]?)\s*$`)

// ParseQuery valida o texto e separa um número de porta digitado no fim.
func ParseQuery(raw, cityID string) (Query, error) {
	t := strings.Join(strings.Fields(raw), " ")
	q := Query{Text: t, CityID: strings.TrimSpace(cityID), Limit: 10}
	if m := trailingNumber.FindStringSubmatch(t); m != nil && len([]rune(strings.TrimSpace(m[1]))) >= 3 {
		q.Text, q.NumberHint = strings.TrimSpace(m[1]), m[2]
	}
	if n := len([]rune(q.Text)); n < 3 || n > 120 {
		return Query{}, apperr.New(apperr.ErrInvalid, "digite de 3 a 120 caracteres para buscar")
	}
	return q, nil
}

func strength(score float64) string {
	if score >= StrongThreshold {
		return "strong"
	}
	return "weak"
}

// Search consulta correções do tenant (RLS) e a base global. Não chama provedor.
func Search(ctx context.Context, tx pgx.Tx, q Query) ([]Suggestion, error) {
	var city any
	if q.CityID != "" {
		city = q.CityID
	}
	out := []Suggestion{}
	for _, run := range []func() ([]Suggestion, error){
		func() ([]Suggestion, error) { return searchCorrections(ctx, tx, q.Text, city) },
		func() ([]Suggestion, error) { return searchStreets(ctx, tx, q.Text, city) },
		func() ([]Suggestion, error) { return searchLocalities(ctx, tx, q.Text, city) },
	} {
		s, err := run()
		if err != nil {
			return nil, err
		}
		out = append(out, s...)
	}
	// score = as palavras da busca estão no nome; sim = os textos inteiros se parecem. A soma evita
	// que "são roque" traga dez "Estrada ... São Roque" antes do distrito São Roque.
	// No empate: correção do estabelecimento > rua > localidade.
	rank := map[string]int{"correction": 0, "street": 1, "locality": 2}
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := out[i].score+out[i].sim, out[j].score+out[j].sim; a != b {
			return a > b
		}
		return rank[out[i].Kind] < rank[out[j].Kind]
	})
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	for i := range out {
		out[i].Strength = strength(out[i].score)
	}
	return out, nil
}

const pointCols = `CASE WHEN %[1]s IS NULL THEN NULL ELSE public.ST_Y(%[1]s::public.geometry) END,
	CASE WHEN %[1]s IS NULL THEN NULL ELSE public.ST_X(%[1]s::public.geometry) END`

func point(col string) string { return strings.ReplaceAll(pointCols, "%[1]s", col) }

func collect(rows pgx.Rows, build func(s *Suggestion)) ([]Suggestion, error) {
	defer rows.Close()
	out := []Suggestion{}
	for rows.Next() {
		var s Suggestion
		if err := rows.Scan(&s.Ref, &s.Street, &s.District, &s.City, &s.State, &s.PostalCode,
			&s.Lat, &s.Lng, &s.score, &s.sim, &s.MatchedVia); err != nil {
			return nil, apperr.FromDB(err)
		}
		build(&s)
		out = append(out, s)
	}
	return out, apperr.FromDB(rows.Err())
}

func searchStreets(ctx context.Context, tx pgx.Tx, text string, city any) ([]Suggestion, error) {
	rows, err := tx.Query(ctx, `
		WITH q AS (SELECT app.lai_norm($1) AS n),
		hit AS (
		  SELECT s.id, greatest(public.word_similarity(q.n, s.name_norm), public.word_similarity(s.name_norm, q.n)) AS sc, public.similarity(q.n, s.name_norm) AS sim, '' AS via
		    FROM app.lai_streets s, q
		   WHERE q.n OPERATOR(public.<%) s.name_norm OR s.name_norm OPERATOR(public.<%) q.n OR s.name_norm LIKE q.n || '%'
		  UNION ALL
		  SELECT a.street_id, greatest(public.word_similarity(q.n, a.alias_norm), public.word_similarity(a.alias_norm, q.n)), public.similarity(q.n, a.alias_norm), a.alias
		    FROM app.lai_aliases a, q
		   WHERE a.street_id IS NOT NULL AND (q.n OPERATOR(public.<%) a.alias_norm OR a.alias_norm OPERATOR(public.<%) q.n OR a.alias_norm LIKE q.n || '%')
		),
		best AS (SELECT DISTINCT ON (id) id, sc, sim, via FROM hit ORDER BY id, sc + sim DESC)
		SELECT 'street:' || s.id, s.name, coalesce(d.name, ''), c.name, c.state_code, s.postal_code,
		       `+point("s.center")+`, b.sc, b.sim, b.via
		  FROM best b
		  JOIN app.lai_streets s ON s.id = b.id
		  JOIN app.lai_localities c ON c.id = s.city_id
		  LEFT JOIN app.lai_localities d ON d.id = s.district_id
		 WHERE ($2::uuid IS NULL OR s.city_id = $2::uuid)
		 ORDER BY b.sc + b.sim DESC, s.name
		 LIMIT 20`, text, city)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	return collect(rows, func(s *Suggestion) {
		s.Kind, s.Source, s.Precision = "street", "lai", PrecisionStreet
		s.Label = joinLabel(s.Street, s.District, s.City, s.State)
	})
}

func searchLocalities(ctx context.Context, tx pgx.Tx, text string, city any) ([]Suggestion, error) {
	rows, err := tx.Query(ctx, `
		WITH q AS (SELECT app.lai_norm($1) AS n),
		hit AS (
		  SELECT l.id, greatest(public.word_similarity(q.n, l.name_norm), public.word_similarity(l.name_norm, q.n)) AS sc, public.similarity(q.n, l.name_norm) AS sim, '' AS via
		    FROM app.lai_localities l, q
		   WHERE l.kind IN ('district','community','rural_locality')
		     AND (q.n OPERATOR(public.<%) l.name_norm OR l.name_norm OPERATOR(public.<%) q.n OR l.name_norm LIKE q.n || '%')
		  UNION ALL
		  SELECT a.locality_id, greatest(public.word_similarity(q.n, a.alias_norm), public.word_similarity(a.alias_norm, q.n)), public.similarity(q.n, a.alias_norm), a.alias
		    FROM app.lai_aliases a JOIN app.lai_localities l ON l.id = a.locality_id, q
		   WHERE l.kind IN ('district','community','rural_locality')
		     AND (q.n OPERATOR(public.<%) a.alias_norm OR a.alias_norm OPERATOR(public.<%) q.n OR a.alias_norm LIKE q.n || '%')
		),
		best AS (SELECT DISTINCT ON (id) id, sc, sim, via FROM hit ORDER BY id, sc + sim DESC)
		SELECT 'locality:' || l.id, '', l.name, c.name, coalesce(nullif(l.state_code, ''), c.state_code), '',
		       `+point("l.center")+`, b.sc, b.sim, b.via
		  FROM best b
		  JOIN app.lai_localities l ON l.id = b.id
		  JOIN app.lai_localities c ON c.id = l.parent_id AND c.kind = 'city'
		 WHERE ($2::uuid IS NULL OR c.id = $2::uuid)
		 ORDER BY b.sc + b.sim DESC, l.name
		 LIMIT 20`, text, city)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	return collect(rows, func(s *Suggestion) {
		s.Kind, s.Source, s.Precision = "locality", "lai", PrecisionLocality
		s.Label = joinLabel(s.District, s.City, s.State)
	})
}

func searchCorrections(ctx context.Context, tx pgx.Tx, text string, city any) ([]Suggestion, error) {
	// RLS garante que só as correções do tenant corrente aparecem.
	rows, err := tx.Query(ctx, `
		WITH q AS (SELECT app.lai_norm($1) AS n)
		SELECT 'correction:' || k.id, coalesce(s.name, ''), coalesce(d.name, ''), c.name, c.state_code,
		       coalesce(s.postal_code, ''), `+point("k.location")+`,
		       greatest(public.word_similarity(q.n, k.text_norm), public.word_similarity(k.text_norm, q.n)) AS sc,
		       public.similarity(q.n, k.text_norm) AS sim, k.text
		  FROM app.lai_corrections k
		  CROSS JOIN q
		  LEFT JOIN app.lai_streets s ON s.id = k.street_id
		  LEFT JOIN app.lai_localities d ON d.id = coalesce(k.locality_id, s.district_id)
		  JOIN app.lai_localities c ON c.id = coalesce(s.city_id, d.parent_id)
		 WHERE k.retired_at IS NULL
		   AND (q.n OPERATOR(public.<%) k.text_norm OR k.text_norm OPERATOR(public.<%) q.n OR k.text_norm LIKE q.n || '%')
		   AND ($2::uuid IS NULL OR c.id = $2::uuid)
		 ORDER BY 9 DESC, 10 DESC
		 LIMIT 20`, text, city)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	return collect(rows, func(s *Suggestion) {
		s.Kind, s.Source, s.Precision = "correction", "correction", PrecisionPoint
		s.sim = 1 // com a mesma nota, a correção da loja continua vindo primeiro
		s.Label = s.MatchedVia + " — " + joinLabel(s.Street, s.District, s.City, s.State)
	})
}

func joinLabel(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, ", ")
}
