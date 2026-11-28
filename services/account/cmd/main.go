package main

import (
	"log"
	"time"

	"github.com/akash1723tripathi/go-microservices/account"
	"github.com/akash1723tripathi/go-microservices/auth"
	"github.com/kelseyhightower/envconfig"
	"github.com/tinrab/retry"
)

type Config struct {
	DatabaseURL string `envconfig:"DATABASE_URL" required:"true"`
	// JWTSecret signs access tokens; the gateway must use the same value.
	JWTSecret string `envconfig:"JWT_SECRET" required:"true"`
	// AdminEmails get the admin role when they register (comma-separated).
	AdminEmails []string `envconfig:"ADMIN_EMAILS"`
}

func main() {
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		log.Fatal(err)
	}
	signer, err := auth.NewSigner(cfg.JWTSecret)
	if err != nil {
		log.Fatal(err)
	}

	var r account.Repository
	retry.ForeverSleep(2*time.Second, func(_ int) (err error) {
		r, err = account.NewPostgresRepository(cfg.DatabaseURL)
		if err != nil {
			log.Println(err)
		}
		return
	})
	defer r.Close()

	log.Println("Listening on port 8080...")
	s := account.NewService(r, signer, cfg.AdminEmails)
	log.Fatal(account.ListenGRPC(s, 8080))
}
