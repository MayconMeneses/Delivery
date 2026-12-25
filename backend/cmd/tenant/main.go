// Comando do operador da plataforma: cria um estabelecimento real e o usuário proprietário (M6).
// Roda com o papel da aplicação (delivery_app), como o cadastro feito pela própria API: o RLS vale.
//
//	DELIVERY_APP_DSN=... DELIVERY_OWNER_PASSWORD=... tenant create -name "Pizzaria X" -owner-email dono@pizzariax.com.br -owner-name "Fulano"
//
//	DELIVERY_APP_DSN=... DELIVERY_OWNER_PASSWORD=... tenant reset-owner -login dono@pizzariax.com.br
//
// reset-owner é para o proprietário que esqueceu a senha: grava a nova e encerra as sessões dele. Confirme
// antes que é a pessoa mesmo. O resto da equipe recupera o acesso pela tela Equipe.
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

	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/tenancy"
)

const usage = `uso: tenant create -name NOME -owner-email EMAIL -owner-name NOME
     tenant reset-owner -login EMAIL_OU_CELULAR
(senha em DELIVERY_OWNER_PASSWORD)`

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
	if len(args) > 0 && args[0] == "reset-owner" {
		return resetOwner(ctx, args[1:], getenv, out)
	}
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
	pool, pw, err := connect(ctx, getenv)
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

// connect lê o banco e a senha do ambiente e confere a senha antes de abrir a conexão.
func connect(ctx context.Context, getenv func(string) string) (*pgxpool.Pool, string, error) {
	dsn, pw := getenv("DELIVERY_APP_DSN"), getenv("DELIVERY_OWNER_PASSWORD")
	if dsn == "" {
		return nil, "", errors.New("defina DELIVERY_APP_DSN")
	}
	if len([]rune(pw)) < minOwnerPassword {
		return nil, "", fmt.Errorf("defina DELIVERY_OWNER_PASSWORD com pelo menos %d caracteres", minOwnerPassword)
	}
	pool, err := pgxpool.New(ctx, dsn)
	return pool, pw, err
}

func resetOwner(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	fs := flag.NewFlagSet("reset-owner", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	login := fs.String("login", "", "e-mail ou celular do proprietário")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%v\n%s", err, usage)
	}
	if fs.NArg() > 0 || strings.TrimSpace(*login) == "" {
		return errors.New(usage)
	}
	pool, pw, err := connect(ctx, getenv)
	if err != nil {
		return err
	}
	defer pool.Close()
	err = auth.New(pool).ResetOwnerPassword(ctx, *login, pw)
	if errors.Is(err, apperr.ErrNotFound) {
		return errors.New("nenhum login com este e-mail ou celular; nada mudou")
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(out, "senha do proprietário trocada; as sessões dele foram encerradas")
	return nil
}
