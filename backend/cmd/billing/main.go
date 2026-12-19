// Comando do operador da plataforma para a assinatura dos estabelecimentos (D-08).
// Roda com o papel delivery_migrator; nenhum usuário de estabelecimento consegue fazer isto.
//
//	DELIVERY_MIGRATOR_DSN=... go run ./cmd/billing status [-tenant <id>]
//	DELIVERY_MIGRATOR_DSN=... go run ./cmd/billing pay -tenant <id> -until 2027-01-31 -receipt "Pix E123..." -by "Maycon" [-amount 99,90]
//	DELIVERY_MIGRATOR_DSN=... go run ./cmd/billing price -amount 99,90 -by "Maycon"
//
// "pay" vale o registro mais recente: para corrigir uma data digitada errada, registre de novo.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/billing"
	"github.com/delivery/backend/internal/finance"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "billing:", err)
		os.Exit(1)
	}
}

const usage = "uso: billing status [-tenant ID] | pay -tenant ID -until AAAA-MM-DD -receipt TEXTO -by NOME [-amount 99,90] | price -amount 99,90 -by NOME"

func run(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	dsn := os.Getenv("DELIVERY_MIGRATOR_DSN")
	if dsn == "" {
		return errors.New("defina DELIVERY_MIGRATOR_DSN")
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)

	switch args[0] {
	case "status":
		fs := flag.NewFlagSet("status", flag.ContinueOnError)
		tenant := fs.String("tenant", "", "só este estabelecimento (opcional)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		var only []string
		if *tenant != "" {
			only = []string{*tenant}
		}
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			rows, err := billing.Report(ctx, tx, only...)
			if err != nil {
				return err
			}
			fmt.Println("estabelecimento | situação | coberto até | carência até | pedidos no mês | entregadores ativos no mês")
			for _, r := range rows {
				s := r.Subscription
				fmt.Printf("%s %s | %s | %s | %s | %d | %d\n", r.TenantID, r.Name, s.Status, s.CoveredUntil, s.GraceUntil, r.OrdersMonth, r.ActiveCouriers)
			}
			return nil
		})
	case "pay":
		fs := flag.NewFlagSet("pay", flag.ContinueOnError)
		tenant := fs.String("tenant", "", "id do estabelecimento")
		until := fs.String("until", "", "pago até (AAAA-MM-DD, último dia coberto)")
		receipt := fs.String("receipt", "", "referência do comprovante (ex.: id do Pix)")
		by := fs.String("by", "", "quem registra")
		amount := fs.String("amount", "", "valor recebido em reais (opcional)")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		date, err := finance.ParseDate(*until)
		if err != nil || date == nil {
			return errors.New("-until obrigatório no formato AAAA-MM-DD")
		}
		var cents *int64
		if *amount != "" {
			c, err := reais(*amount)
			if err != nil {
				return err
			}
			cents = &c
		}
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			s, err := billing.RecordPayment(ctx, tx, billing.Payment{TenantID: *tenant, PaidUntil: *date, AmountCents: cents, ReceiptRef: *receipt, RecordedBy: *by})
			if err != nil {
				return err
			}
			fmt.Printf("registrado: coberto até %s, situação agora: %s\n", s.CoveredUntil, s.Status)
			return nil
		})
	case "price":
		fs := flag.NewFlagSet("price", flag.ContinueOnError)
		amount := fs.String("amount", "", "preço mensal em reais")
		by := fs.String("by", "", "quem registra")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		c, err := reais(*amount)
		if err != nil {
			return err
		}
		return pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if err := billing.SetPrice(ctx, tx, c, *by); err != nil {
				return err
			}
			fmt.Printf("preço gravado: %d centavos, vigente a partir de agora\n", c)
			return nil
		})
	}
	return errors.New(usage)
}

// reais lê "99,90", "99.90" ou "99" em centavos, sem ponto flutuante.
func reais(v string) (int64, error) {
	v = strings.ReplaceAll(strings.TrimSpace(v), ",", ".")
	whole, frac, _ := strings.Cut(v, ".")
	if len(frac) == 1 {
		frac += "0"
	}
	if frac == "" {
		frac = "00"
	}
	w, err1 := strconv.ParseInt(whole, 10, 64)
	f, err2 := strconv.ParseInt(frac, 10, 64)
	if err1 != nil || err2 != nil || len(frac) != 2 || w < 0 || f < 0 || w > 1_000_000 {
		return 0, fmt.Errorf("valor inválido: %q (use, por exemplo, 99,90)", v)
	}
	return w*100 + f, nil
}
