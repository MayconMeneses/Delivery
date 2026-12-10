// Comando build-cnefe agrega o CSV do CNEFE de um município e imprime o JSON que fica em
// internal/lai/data/cnefe. O CSV original não é versionado.
//
//	go run ./cmd/build-cnefe <arquivo.csv> <código IBGE> <data em que foi baixado> > internal/lai/data/cnefe/<código>.json
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/delivery/backend/internal/cnefebuild"
	"github.com/delivery/backend/internal/lai"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "build-cnefe:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 4 {
		return errors.New("uso: build-cnefe <arquivo.csv> <código IBGE> <AAAA-MM-DD>")
	}
	ms, err := lai.OfficialMunicipalities()
	if err != nil {
		return err
	}
	for _, m := range ms {
		if m.Municipality.IBGEID != os.Args[2] {
			continue
		}
		f, err := os.Open(os.Args[1])
		if err != nil {
			return err
		}
		defer f.Close()
		out, err := cnefebuild.Build(f, m)
		if err != nil {
			return err
		}
		out.Source = "IBGE - CNEFE, Censo Demográfico 2022, agregado por rua e localidade"
		out.License = m.License
		out.RetrievedAt = os.Args[3]
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", " ")
		fmt.Fprintf(os.Stderr, "%d localidades, %d ruas\n", len(out.Localities), len(out.Streets))
		return enc.Encode(out)
	}
	return fmt.Errorf("município %s não está em internal/lai/data", os.Args[2])
}
