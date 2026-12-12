package store

type Config struct {
	RedisAddr string `envconfig:"REDIS_ADDR" default:"localhost:6379"`
}
