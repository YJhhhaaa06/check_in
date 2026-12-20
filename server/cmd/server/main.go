package main

import (
	"log"
	"net/http"

	"checkin/internal/contract"
	"checkin/internal/mutual"
	"checkin/internal/platform"
)

func main() {
	if err := platform.InitDB(); err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	if err := contract.BackfillBudgets(); err != nil {
		log.Fatalf("初始化数据库失败: 迁移: %v", err)
	}
	go contract.StartMilestoneLoop()
	go mutual.StartMutualLoop()

	mux := http.NewServeMux()
	registerRoutes(mux)

	addr := ":" + platform.EnvOr("PORT", "8080")
	log.Printf("服务启动: http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	platform.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
