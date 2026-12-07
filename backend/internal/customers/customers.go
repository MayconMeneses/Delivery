// Package customers mantém clientes e seus endereços.
// No M1 o endereço é confirmado manualmente (hipótese H-05). Geocodificação entra no M2.
package customers

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/lai"
	"github.com/delivery/backend/internal/platform/apperr"
)

type Customer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Notes   string `json:"notes"`
	Version int32  `json:"version"`
}

type CreateInput struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	Notes string `json:"notes"`
}

// Create cadastra um cliente. Não há fusão automática por telefone (seção 11).
func Create(ctx context.Context, tx pgx.Tx, actor string, in CreateInput) (Customer, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = strings.TrimSpace(in.Phone)
	if in.Name == "" {
		return Customer{}, apperr.New(apperr.ErrInvalid, "nome do cliente é obrigatório")
	}
	c := Customer{Name: in.Name, Phone: in.Phone, Notes: in.Notes, Version: 1}
	err := tx.QueryRow(ctx, `INSERT INTO app.customers (name, phone, notes) VALUES ($1, $2, $3) RETURNING id`,
		in.Name, in.Phone, in.Notes).Scan(&c.ID)
	if err != nil {
		return Customer{}, apperr.FromDB(err)
	}
	return c, audit.Record(ctx, tx, actor, "customer.created", "customer", c.ID, nil, c)
}

// Get busca um cliente do tenant corrente.
func Get(ctx context.Context, tx pgx.Tx, id string) (Customer, error) {
	var c Customer
	err := tx.QueryRow(ctx, `SELECT id, name, phone, notes, version FROM app.customers WHERE id = $1`, id).
		Scan(&c.ID, &c.Name, &c.Phone, &c.Notes, &c.Version)
	return c, apperr.FromDB(err)
}

// Search busca por trecho de nome ou telefone, limitado.
func Search(ctx context.Context, tx pgx.Tx, term string, limit int) ([]Customer, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := tx.Query(ctx, `
		SELECT id, name, phone, notes, version FROM app.customers
		WHERE $1 = '' OR name ILIKE '%' || $1 || '%' OR phone LIKE '%' || $1 || '%'
		ORDER BY name LIMIT $2`, likeEscape(strings.TrimSpace(term)), limit)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Customer, error) {
		var c Customer
		err := r.Scan(&c.ID, &c.Name, &c.Phone, &c.Notes, &c.Version)
		return c, err
	})
}

type AddressInput struct {
	Label      string   `json:"label"`
	Street     string   `json:"street"`
	Number     string   `json:"number"`
	Complement string   `json:"complement"`
	District   string   `json:"district"`
	City       string   `json:"city"`
	State      string   `json:"state"`
	PostalCode string   `json:"postal_code"`
	Reference  string   `json:"reference"`
	Lat        *float64 `json:"lat"`
	Lng        *float64 `json:"lng"`
	// LocationConfirmed indica que um humano conferiu o marcador no mapa.
	LocationConfirmed bool `json:"location_confirmed"`
	// Source diz de onde veio o endereço: manual (padrão), lai ou correction.
	// SourceRef é a sugestão escolhida explicitamente ("street:<id>", ...).
	Source    string `json:"source"`
	SourceRef string `json:"source_ref"`
}

type Address struct {
	ID         string `json:"id"`
	CustomerID string `json:"customer_id"`
	AddressInput
	Quality   string `json:"quality"`
	Precision string `json:"precision"`
	// LocationAccuracyM é a precisão do GPS (metros) quando o ponto veio de uma observação aceita.
	LocationAccuracyM *float32 `json:"location_accuracy_m"`
	Version           int32    `json:"version"`
}

func (in *AddressInput) normalize() (quality string, err error) {
	in.Street = strings.TrimSpace(in.Street)
	in.City = strings.TrimSpace(in.City)
	if in.Street == "" || in.City == "" {
		return "", apperr.New(apperr.ErrInvalid, "logradouro e cidade são obrigatórios")
	}
	if (in.Lat == nil) != (in.Lng == nil) {
		return "", apperr.New(apperr.ErrInvalid, "latitude e longitude devem vir juntas")
	}
	if in.Lat == nil {
		if in.LocationConfirmed {
			return "", apperr.New(apperr.ErrInvalid, "não há coordenada para confirmar")
		}
		return "unverified", nil
	}
	if *in.Lat < -90 || *in.Lat > 90 || *in.Lng < -180 || *in.Lng > 180 {
		return "", apperr.New(apperr.ErrInvalid, "coordenadas fora do intervalo válido")
	}
	if in.LocationConfirmed {
		return "confirmed_manual", nil
	}
	return "approximate", nil
}

// provenance confere a origem declarada e calcula a precisão no servidor (o cliente não a escolhe).
func (in *AddressInput) provenance(ctx context.Context, tx pgx.Tx) (precision string, err error) {
	in.Source, in.SourceRef = strings.TrimSpace(in.Source), strings.TrimSpace(in.SourceRef)
	if in.Source == "" {
		in.Source = "manual"
	}
	switch in.Source {
	case "manual":
		if in.SourceRef != "" {
			return "", apperr.New(apperr.ErrInvalid, "endereço manual não leva referência de sugestão")
		}
		precision = "unknown"
	case "lai", "correction":
		if precision, err = lai.ResolveRef(ctx, tx, in.Source, in.SourceRef); err != nil {
			return "", err
		}
	case "provider":
		return "", apperr.New(apperr.ErrInvalid, "nenhum provedor de mapas configurado ainda (decisão D-03)")
	default:
		return "", apperr.New(apperr.ErrInvalid, "origem do endereço inválida")
	}
	switch {
	case in.Lat == nil:
		precision = "unknown"
	case in.LocationConfirmed:
		precision = "point" // uma pessoa conferiu o marcador
	}
	return precision, nil
}

const addressCols = `id, customer_id, label, street, number, complement, district, city, state, postal_code, reference,
	CASE WHEN location IS NULL THEN NULL ELSE public.ST_Y(location::public.geometry) END,
	CASE WHEN location IS NULL THEN NULL ELSE public.ST_X(location::public.geometry) END,
	quality, source, source_ref, precision, location_accuracy_m, version`

func scanAddress(row pgx.Row) (Address, error) {
	var a Address
	err := row.Scan(&a.ID, &a.CustomerID, &a.Label, &a.Street, &a.Number, &a.Complement, &a.District, &a.City,
		&a.State, &a.PostalCode, &a.Reference, &a.Lat, &a.Lng, &a.Quality, &a.Source, &a.SourceRef, &a.Precision, &a.LocationAccuracyM, &a.Version)
	a.LocationConfirmed = a.Quality == "confirmed_manual"
	return a, apperr.FromDB(err)
}

// AddAddress adiciona um endereço ao cliente. A FK composta impede usar cliente de outro tenant.
func AddAddress(ctx context.Context, tx pgx.Tx, actor, customerID string, in AddressInput) (Address, error) {
	quality, err := in.normalize()
	if err != nil {
		return Address{}, err
	}
	precision, err := in.provenance(ctx, tx)
	if err != nil {
		return Address{}, err
	}
	a, err := scanAddress(tx.QueryRow(ctx, `
		INSERT INTO app.customer_addresses
		  (customer_id, label, street, number, complement, district, city, state, postal_code, reference, location, quality,
		   source, source_ref, precision, located_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,
		  CASE WHEN $11::float8 IS NULL THEN NULL
		       ELSE public.ST_SetSRID(public.ST_MakePoint($12::float8, $11::float8), 4326)::public.geography END,
		  $13, $14, $15, $16, CASE WHEN $11::float8 IS NULL THEN NULL ELSE now() END)
		RETURNING `+addressCols,
		customerID, in.Label, in.Street, in.Number, in.Complement, in.District, in.City, in.State, in.PostalCode,
		in.Reference, in.Lat, in.Lng, quality, in.Source, in.SourceRef, precision))
	if err != nil {
		return Address{}, err
	}
	return a, audit.Record(ctx, tx, actor, "address.created", "customer_address", a.ID, nil, a)
}

// UpdateAddress altera o cadastro. Pedidos já criados guardam snapshot e não mudam (invariante 8).
func UpdateAddress(ctx context.Context, tx pgx.Tx, actor, addressID string, expectedVersion int32, in AddressInput) (Address, error) {
	quality, err := in.normalize()
	if err != nil {
		return Address{}, err
	}
	precision, err := in.provenance(ctx, tx)
	if err != nil {
		return Address{}, err
	}
	before, err := scanAddress(tx.QueryRow(ctx, `SELECT `+addressCols+` FROM app.customer_addresses WHERE id = $1 AND archived_at IS NULL FOR UPDATE`, addressID))
	if err != nil {
		return Address{}, err
	}
	if before.Version != expectedVersion {
		return Address{}, apperr.New(apperr.ErrConflict, "endereço foi alterado por outra pessoa (versão %d)", before.Version)
	}
	a, err := scanAddress(tx.QueryRow(ctx, `
		UPDATE app.customer_addresses SET
		  label=$2, street=$3, number=$4, complement=$5, district=$6, city=$7, state=$8, postal_code=$9, reference=$10,
		  location = CASE WHEN $11::float8 IS NULL THEN NULL
		       ELSE public.ST_SetSRID(public.ST_MakePoint($12::float8, $11::float8), 4326)::public.geography END,
		  quality=$13, source=$14, source_ref=$15, precision=$16,
		  located_at = CASE WHEN $11::float8 IS NULL THEN NULL ELSE now() END,
		  -- a precisão do GPS só continua valendo se o ponto não mudou
		  location_accuracy_m = CASE WHEN location IS NOT NULL AND $11::float8 IS NOT NULL
		         AND public.ST_Y(location::public.geometry) = $11::float8
		         AND public.ST_X(location::public.geometry) = $12::float8
		       THEN location_accuracy_m ELSE NULL END,
		  version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+addressCols,
		addressID, in.Label, in.Street, in.Number, in.Complement, in.District, in.City, in.State, in.PostalCode,
		in.Reference, in.Lat, in.Lng, quality, in.Source, in.SourceRef, precision))
	if err != nil {
		return Address{}, err
	}
	return a, audit.Record(ctx, tx, actor, "address.updated", "customer_address", a.ID, before, a)
}

// ListAddresses devolve os endereços ativos do cliente (o mais recente primeiro).
func ListAddresses(ctx context.Context, tx pgx.Tx, customerID string) ([]Address, error) {
	rows, err := tx.Query(ctx, `SELECT `+addressCols+` FROM app.customer_addresses
		 WHERE customer_id = $1 AND archived_at IS NULL ORDER BY created_at DESC LIMIT 50`, customerID)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Address{}
	for rows.Next() {
		a, err := scanAddress(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, apperr.FromDB(rows.Err())
}

// likeEscape faz "%" e "_" digitados na busca valerem como texto, não como curinga.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s)
}

// Update altera os dados do cliente com controle de versão. Não mexe em pedidos já feitos.
func Update(ctx context.Context, tx pgx.Tx, actor, id string, expectedVersion int32, in CreateInput) (Customer, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.Phone = strings.TrimSpace(in.Phone)
	if in.Name == "" {
		return Customer{}, apperr.New(apperr.ErrInvalid, "nome do cliente é obrigatório")
	}
	before, err := Get(ctx, tx, id)
	if err != nil {
		return Customer{}, err
	}
	c := Customer{ID: id, Name: in.Name, Phone: in.Phone, Notes: in.Notes}
	err = tx.QueryRow(ctx, `
		UPDATE app.customers SET name = $3, phone = $4, notes = $5, version = version + 1, updated_at = now()
		 WHERE id = $1 AND version = $2 RETURNING version`, id, expectedVersion, in.Name, in.Phone, in.Notes).Scan(&c.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return Customer{}, apperr.New(apperr.ErrConflict, "cliente alterado por outra pessoa (versão %d, esperada %d)", before.Version, expectedVersion)
	}
	if err != nil {
		return Customer{}, apperr.FromDB(err)
	}
	return c, audit.Record(ctx, tx, actor, "customer.updated", "customer", id, before, c)
}

// ArchiveAddress tira o endereço da lista de escolha. Nada é apagado: pedidos antigos
// continuam com a cópia do endereço.
func ArchiveAddress(ctx context.Context, tx pgx.Tx, actor, addressID string, expectedVersion int32) (Address, error) {
	a, err := scanAddress(tx.QueryRow(ctx, `
		UPDATE app.customer_addresses SET archived_at = now(), version = version + 1
		 WHERE id = $1 AND version = $2 AND archived_at IS NULL
		 RETURNING `+addressCols, addressID, expectedVersion))
	if apperr.IsNotFound(err) {
		var exists bool
		if e := tx.QueryRow(ctx, `SELECT true FROM app.customer_addresses WHERE id = $1`, addressID).Scan(&exists); e != nil {
			return Address{}, apperr.FromDB(e)
		}
		return Address{}, apperr.New(apperr.ErrConflict, "endereço já arquivado ou alterado por outra pessoa")
	}
	if err != nil {
		return Address{}, err
	}
	return a, audit.Record(ctx, tx, actor, "address.archived", "customer_address", addressID, nil, map[string]any{"version": a.Version})
}

// SetObservedLocation aplica ao endereço um ponto observado e aceito por uma pessoa.
// Fica com precisão "point" e qualidade "approximate" (GPS sem conferência em mapa);
// "confirmed_manual" só com revisão no mapa (depende da D-03). Pedidos antigos não mudam.
func SetObservedLocation(ctx context.Context, tx pgx.Tx, actor, addressID string, lat, lng float64, accuracyM float32) (Address, error) {
	before, err := scanAddress(tx.QueryRow(ctx, `SELECT `+addressCols+` FROM app.customer_addresses
		 WHERE id = $1 AND archived_at IS NULL FOR UPDATE`, addressID))
	if err != nil {
		return Address{}, err
	}
	a, err := scanAddress(tx.QueryRow(ctx, `
		UPDATE app.customer_addresses SET
		  location = public.ST_SetSRID(public.ST_MakePoint($3::float8, $2::float8), 4326)::public.geography,
		  quality = 'approximate', precision = 'point', location_accuracy_m = $4, located_at = now(),
		  version = version + 1, updated_at = now()
		WHERE id = $1
		RETURNING `+addressCols, addressID, lat, lng, accuracyM))
	if err != nil {
		return Address{}, err
	}
	return a, audit.Record(ctx, tx, actor, "address.location_observed", "customer_address", a.ID, before, a)
}
