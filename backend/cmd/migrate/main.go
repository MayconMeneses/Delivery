// Comando migrate: aplica as migrations com o papel delivery_migrator.
// Uso: DELIVERY_MIGRATOR_DSN=... go run ./cmd/migrate
package main

import (
	"context"
	"log"
	"os"

	"github.com/delivery/backend/internal/platform/db"
)

func main() {
	dsn := os.Getenv("DELIVERY_MIGRATOR_DSN")
	if dsn == "" {
		log.Fatal("defina DELIVERY_MIGRATOR_DSN")
	}
	if err := db.Migrate(context.Background(), dsn); err != nil {
		log.Fatalf("migrations falharam: %v", err)
	}
	log.Println("migrations aplicadas")
}
