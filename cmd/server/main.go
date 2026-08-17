package main

import (
	"log"
	"net/http"
	"os"

	"showcase-inspection/internal/clock"
	"showcase-inspection/internal/httpapi"
	"showcase-inspection/internal/service"
	"showcase-inspection/internal/store"
)

func main() {
	memStore := store.NewMemStore()
	realClock := clock.RealClock{}
	svc := service.NewService(memStore, realClock)
	handler := httpapi.NewHandler(svc)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("展柜微环境巡检服务启动，监听 :%s", port)
	if err := http.ListenAndServe(":"+port, handler); err != nil {
		log.Fatal(err)
	}
}
