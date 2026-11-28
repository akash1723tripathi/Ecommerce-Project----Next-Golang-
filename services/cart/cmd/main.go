package main

import (
	"context"
	"log"
	"time"

	"github.com/akash1723tripathi/go-microservices/cart"
	"github.com/kelseyhightower/envconfig"
	"github.com/redis/go-redis/v9"
	"github.com/tinrab/retry"
)

type Config struct {
	RedisURL string `envconfig:"REDIS_URL" required:"true"`
	// CartTTL is how long an untouched cart lives.
	CartTTL time.Duration `envconfig:"CART_TTL" default:"720h"`
}

func main() {
	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		log.Fatal(err)
	}
	opts, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		log.Fatal(err)
	}
	rdb := redis.NewClient(opts)
	defer rdb.Close()
	retry.ForeverSleep(2*time.Second, func(_ int) error {
		err := rdb.Ping(context.Background()).Err()
		if err != nil {
			log.Println(err)
		}
		return err
	})

	log.Println("Listening on port 8080...")
	log.Fatal(cart.ListenGRPC(cart.NewService(rdb, cfg.CartTTL), 8080))
}
