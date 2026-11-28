package main

import (
	"log"
	"net/http"

	"github.com/99designs/gqlgen/graphql/handler"
	"github.com/99designs/gqlgen/graphql/handler/extension"
	"github.com/99designs/gqlgen/graphql/handler/transport"
	"github.com/99designs/gqlgen/graphql/playground"
	"github.com/akash1723tripathi/go-microservices/auth"
	graphqlserver "github.com/akash1723tripathi/go-microservices/graphql"
	"github.com/kelseyhightower/envconfig"
)

type AppConfig struct {
	AccountURL string `envconfig:"ACCOUNT_SERVICE_URL" required:"true"`
	CatalogURL string `envconfig:"CATALOG_SERVICE_URL" required:"true"`
	OrderURL   string `envconfig:"ORDER_SERVICE_URL" required:"true"`
	CartURL    string `envconfig:"CART_SERVICE_URL" required:"true"`
	PaymentURL string `envconfig:"PAYMENT_SERVICE_URL" required:"true"`
	// JWTSecret verifies access tokens; must match the account service.
	JWTSecret string `envconfig:"JWT_SECRET" required:"true"`
}

func main() {
	var cfg AppConfig
	if err := envconfig.Process("", &cfg); err != nil {
		log.Fatal(err)
	}
	signer, err := auth.NewSigner(cfg.JWTSecret)
	if err != nil {
		log.Fatal(err)
	}

	s, err := graphqlserver.NewGraphQLServer(cfg.AccountURL, cfg.CatalogURL, cfg.OrderURL, cfg.CartURL, cfg.PaymentURL)
	if err != nil {
		log.Fatal(err)
	}

	srv := handler.New(s.ToExecutableSchema())
	srv.AddTransport(transport.Options{})
	srv.AddTransport(transport.GET{})
	srv.AddTransport(transport.POST{})
	srv.Use(extension.Introspection{})

	http.Handle("/graphql", graphqlserver.AuthMiddleware(signer, srv))
	http.Handle("/playground", playground.Handler("GraphQL playground", "/graphql"))
	http.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	log.Println("GraphQL gateway listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
