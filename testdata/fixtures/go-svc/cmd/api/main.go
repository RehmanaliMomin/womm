package main

import (
	"fmt"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	dsn := os.Getenv("DATABASE_URL")
	if v, ok := os.LookupEnv("FEATURE_FLAGS"); ok {
		fmt.Println(v)
	}
	fmt.Println(port, dsn)
}
