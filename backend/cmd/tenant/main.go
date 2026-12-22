// Comando do operador da plataforma: cria um estabelecimento real e o usuário proprietário (M6).
// Roda com o papel da aplicação (delivery_app), como o cadastro feito pela própria API: o RLS vale.
//
//	DELIVERY_APP_DSN=... DELIVERY_OWNER_PASSWORD=... tenant create -name "Pizzaria X" -owner-email dono@pizzariax.com.br -owner-name "Fulano"
//
// A senha inicial do proprietário vem de DELIVERY_OWNER_PASSWORD (mínimo 12 caracteres), nunca da linha de
// comando (fica no histórico do terminal e na lista de processos), e não é impressa. Mande-a ao dono por
// um canal separado. O estabelecimento começa no teste grátis da assinatura (D-08); o ponto de saída das
// rotas o próprio dono marca no painel.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/tenancy"
)

const usage = `uso: tenant create -name NOME -owner-email EMAIL -owner-name NOME  (senha em DELIVERY_OWNER_PASSWORD)`

// minOwnerPassword: acima do mínimo geral (10) porque é a conta com todos os poderes do estabelecimento.
const minOwnerPassword = 12

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "tenant:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	if len(args) == 0 || args[0] != "create" {
		return errors.New(usage)
	}
	fs := flag.NewFlagSet("create", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	name := fs.String("name", "", "nome do estabelecimento")
	email := fs.String("owner-email", "", "e-mail do proprietário (login)")
	ownerName := fs.String("owner-name", "", "nome do proprietário")
	if err := fs.Parse(args[1:]); err != nil {
		return fmt.Errorf("%v\n%s", err, usage)
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("argumento sobrando (não repetido aqui; a senha não vai na linha de comando)\n%s", usage)
	}
	if strings.TrimSpace(*name) == "" || strings.TrimSpace(*email) == "" || strings.TrimSpace(*ownerName) == "" {
		return errors.New(usage)
	}
	dsn, pw := getenv("DELIVERY_APP_DSN"), getenv("DELIVERY_OWNER_PASSWORD")
	if dsn == "" {
		return errors.New("defina DELIVERY_APP_DSN")
	}
	if len([]rune(pw)) < minOwnerPassword {
		return fmt.Errorf("defina DELIVERY_OWNER_PASSWORD com pelo menos %d caracteres", minOwnerPassword)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer pool.Close()
	p, err := tenancy.Provision(ctx, pool, strings.TrimSpace(*name), tenancy.NewUser{
		Email: *email, Name: *ownerName, Password: pw,
	})
	if errors.Is(err, apperr.ErrConflict) {
		return fmt.Errorf("já existe um usuário com o e-mail %s; nada foi criado", strings.ToLower(strings.TrimSpace(*email)))
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "estabelecimento criado: %s (id %s)\nproprietário: %s (login pelo painel com a senha de DELIVERY_OWNER_PASSWORD)\n",
		strings.TrimSpace(*name), p.TenantID, strings.ToLower(strings.TrimSpace(*email)))
	return nil
}
