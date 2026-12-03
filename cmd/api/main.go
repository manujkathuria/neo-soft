package main

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/labstack/echo/v5"
)

func newRouter() *echo.Echo {
	router := echo.New()
	router.GET("/healthz", func(c *echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})
	return router
}

func main() {
	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           newRouter(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("API listening on %s", server.Addr)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
