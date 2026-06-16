package main

import (
	"log"
	"net/http"
	"os"

	"github.com/example/razorpay-template/razorpay"
	"github.com/example/razorpay-template/transport"
)

func main() {
	cfg, err := razorpay.LoadConfigFromEnv()
	if err != nil {
		log.Fatalf("config error: %v", err)
	}

	client := razorpay.New(cfg, ExampleHooks{})

	mux := http.NewServeMux()
	transport.NewHandler(client).RegisterRoutes(mux)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Printf("razorpay template server listening on :%s", port)
	if err := http.ListenAndServe(":"+port, mux); err != nil {
		log.Fatal(err)
	}
}
