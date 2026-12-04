package main

import (
	"log"
	"os"
)

func main() {
	if err := run(); err != nil {
		log.Printf("API stopped with an error: %v", err)
		os.Exit(1)
	}
}
