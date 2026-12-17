// Command migrate applies the content service's migrations to DB_DSN.
package main

import (
	"os"

	"github.com/iBlog/iblog-ms-go-content/internal/app/runx"
	"github.com/iBlog/iblog-ms-go-content/migrations"
)

func main() {
	if err := runx.Migrate(migrations.FS, os.Args[1:]); err != nil {
		runx.Fatal("content migrate", err)
	}
}
