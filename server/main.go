package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
)

func main() {
	if err := initDB(); err != nil {
		log.Fatalf("初始化数据库失败: %v", err)
	}
	go startMilestoneLoop()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", handleHealth)
	mux.HandleFunc("POST /api/auth/register", handleRegister)
	mux.HandleFunc("POST /api/auth/login", handleLogin)
	mux.HandleFunc("POST /api/auth/logout", handleLogout)
	mux.HandleFunc("GET /api/auth/me", handleMe)
	mux.Handle("POST /api/auth/password", requireUser(http.HandlerFunc(handleChangePassword)))
	mux.Handle("GET /api/budget", withUser(http.HandlerFunc(handleGetBudget)))
	mux.Handle("PUT /api/budget", withUser(http.HandlerFunc(handleSetBudget)))
	mux.Handle("GET /api/friends", requireUser(http.HandlerFunc(handleListFriends)))
	mux.Handle("DELETE /api/friends/{id}", requireUser(http.HandlerFunc(handleRemoveFriend)))
	mux.Handle("GET /api/friends/requests", requireUser(http.HandlerFunc(handleListFriendRequests)))
	mux.Handle("POST /api/friends/requests", requireUser(http.HandlerFunc(handleSendFriendRequest)))
	mux.Handle("POST /api/friends/requests/{id}/accept", requireUser(http.HandlerFunc(handleAcceptFriendRequest)))
	mux.Handle("POST /api/friends/requests/{id}/decline", requireUser(http.HandlerFunc(handleDeclineFriendRequest)))
	mux.Handle("POST /api/friends/invites", requireUser(http.HandlerFunc(handleCreateFriendInvite)))
	mux.HandleFunc("GET /api/friends/invites/{token}", handleGetFriendInvite)
	mux.Handle("POST /api/friends/invites/{token}/accept", requireUser(http.HandlerFunc(handleAcceptFriendInvite)))
	mux.Handle("GET /api/notifications", requireUser(http.HandlerFunc(handleListNotifications)))
	mux.Handle("POST /api/notifications/read", requireUser(http.HandlerFunc(handleMarkNotificationsRead)))
	mux.Handle("GET /api/contracts", withUser(http.HandlerFunc(handleListContracts)))
	mux.Handle("POST /api/contracts", withUser(http.HandlerFunc(handleCreateContract)))
	mux.Handle("GET /api/contracts/{id}", withUser(http.HandlerFunc(handleGetContract)))
	mux.Handle("PATCH /api/contracts/{id}", withUser(http.HandlerFunc(handleUpdateContract)))
	mux.Handle("POST /api/contracts/{id}/strict", withUser(http.HandlerFunc(handleSetStrict)))
	mux.Handle("POST /api/contracts/{id}/extension", withUser(http.HandlerFunc(handleUseExtension)))
	mux.Handle("POST /api/contracts/{id}/checkins", withUser(http.HandlerFunc(handleCheckin)))
	mux.Handle("DELETE /api/contracts/{id}/checkins/{key}", withUser(http.HandlerFunc(handleCancelCheckin)))
	mux.Handle("POST /api/contracts/{id}/goals", withUser(http.HandlerFunc(handleAddGoal)))
	mux.Handle("PATCH /api/contracts/{id}/goals/{key}", withUser(http.HandlerFunc(handleUpdateGoal)))
	mux.Handle("DELETE /api/contracts/{id}/goals/{key}", withUser(http.HandlerFunc(handleDeleteGoal)))
	mux.Handle("POST /api/contracts/{id}/settlement", withUser(http.HandlerFunc(handleSettlement)))
	mux.Handle("GET /api/contracts/{id}/settlement", withUser(http.HandlerFunc(handleGetSettlement)))
	mux.Handle("POST /api/contracts/{id}/supervisor", withUser(http.HandlerFunc(handleCreateSupervisor)))
	mux.Handle("GET /api/contracts/{id}/shares", requireUser(http.HandlerFunc(handleListContractShares)))
	mux.Handle("POST /api/contracts/{id}/shares", requireUser(http.HandlerFunc(handleShareContract)))
	mux.Handle("DELETE /api/contracts/{id}/shares/{userId}", requireUser(http.HandlerFunc(handleUnshareContract)))
	mux.Handle("GET /api/supervised", requireUser(http.HandlerFunc(handleListSupervised)))
	mux.Handle("GET /api/supervised/{id}", requireUser(http.HandlerFunc(handleSupervisedView)))
	mux.HandleFunc("GET /api/share/{token}", handleSharedView)

	addr := ":" + envOr("PORT", "8080")
	log.Printf("服务启动: http://localhost%s", addr)
	if err := http.ListenAndServe(addr, mux); err != nil {
		log.Fatal(err)
	}
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
