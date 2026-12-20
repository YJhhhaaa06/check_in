package main

import (
	"net/http"

	"checkin/internal/auth"
	"checkin/internal/chat"
	"checkin/internal/contract"
	"checkin/internal/mutual"
	"checkin/internal/notify"
	"checkin/internal/profile"
	"checkin/internal/social"
)

// registerRoutes 注册全部 HTTP 路由。
func registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/health", handleHealth)
	mux.HandleFunc("POST /api/auth/register", auth.HandleRegister)
	mux.HandleFunc("POST /api/auth/login", auth.HandleLogin)
	mux.HandleFunc("POST /api/auth/logout", auth.HandleLogout)
	mux.HandleFunc("GET /api/auth/me", auth.HandleMe)
	mux.Handle("PATCH /api/auth/me", auth.RequireUser(http.HandlerFunc(profile.HandleUpdateMe)))
	mux.Handle("POST /api/auth/password", auth.RequireUser(http.HandlerFunc(auth.HandleChangePassword)))
	mux.Handle("GET /api/budget", auth.WithUser(http.HandlerFunc(contract.HandleGetBudget)))
	mux.Handle("PUT /api/budget", auth.WithUser(http.HandlerFunc(contract.HandleSetBudget)))
	mux.Handle("GET /api/friends", auth.RequireUser(http.HandlerFunc(social.HandleListFriends)))
	mux.Handle("DELETE /api/friends/{id}", auth.RequireUser(http.HandlerFunc(social.HandleRemoveFriend)))
	mux.Handle("PUT /api/friends/{id}/remark", auth.RequireUser(http.HandlerFunc(social.HandleSetFriendRemark)))
	mux.Handle("DELETE /api/friends/{id}/remark", auth.RequireUser(http.HandlerFunc(social.HandleClearFriendRemark)))
	mux.Handle("GET /api/friends/requests", auth.RequireUser(http.HandlerFunc(social.HandleListFriendRequests)))
	mux.Handle("POST /api/friends/requests", auth.RequireUser(http.HandlerFunc(social.HandleSendFriendRequest)))
	mux.Handle("POST /api/friends/requests/{id}/accept", auth.RequireUser(http.HandlerFunc(social.HandleAcceptFriendRequest)))
	mux.Handle("POST /api/friends/requests/{id}/decline", auth.RequireUser(http.HandlerFunc(social.HandleDeclineFriendRequest)))
	mux.Handle("POST /api/friends/invites", auth.RequireUser(http.HandlerFunc(social.HandleCreateFriendInvite)))
	mux.HandleFunc("GET /api/friends/invites/{token}", social.HandleGetFriendInvite)
	mux.Handle("POST /api/friends/invites/{token}/accept", auth.RequireUser(http.HandlerFunc(social.HandleAcceptFriendInvite)))
	mux.Handle("GET /api/conversations", auth.RequireUser(http.HandlerFunc(chat.HandleListConversations)))
	mux.Handle("GET /api/conversations/{peerId}/messages", auth.RequireUser(http.HandlerFunc(chat.HandleListConversationMessages)))
	mux.Handle("POST /api/conversations/{peerId}/messages", auth.RequireUser(http.HandlerFunc(chat.HandleSendChatMessage)))
	mux.Handle("POST /api/conversations/{peerId}/read", auth.RequireUser(http.HandlerFunc(chat.HandleReadConversation)))
	mux.Handle("POST /api/conversations/{peerId}/messages/{id}/recall", auth.RequireUser(http.HandlerFunc(chat.HandleRecallChatMessage)))
	mux.Handle("GET /api/events", auth.RequireUser(http.HandlerFunc(chat.HandleEvents)))
	mux.Handle("GET /api/messages", auth.RequireUser(http.HandlerFunc(notify.HandleListThreads)))
	mux.Handle("GET /api/messages/{peerId}", auth.RequireUser(http.HandlerFunc(notify.HandleGetThread)))
	mux.Handle("POST /api/messages/{peerId}/read", auth.RequireUser(http.HandlerFunc(notify.HandleReadThread)))
	mux.Handle("POST /api/notifications/{id}/read", auth.RequireUser(http.HandlerFunc(notify.HandleReadNotification)))
	mux.Handle("GET /api/notifications/{id}/pledge-image", auth.RequireUser(http.HandlerFunc(contract.HandleNotificationPledgeImage)))
	mux.Handle("GET /api/contracts", auth.WithUser(http.HandlerFunc(contract.HandleListContracts)))
	mux.Handle("POST /api/contracts", auth.WithUser(http.HandlerFunc(contract.HandleCreateContract)))
	mux.Handle("GET /api/contracts/{id}", auth.WithUser(http.HandlerFunc(contract.HandleGetContract)))
	mux.Handle("PATCH /api/contracts/{id}", auth.WithUser(http.HandlerFunc(contract.HandleUpdateContract)))
	mux.Handle("PUT /api/contracts/{id}/pledge", auth.WithUser(http.HandlerFunc(contract.HandleSavePledge)))
	mux.Handle("GET /api/contracts/{id}/pledge/image", auth.RequireUser(http.HandlerFunc(contract.HandlePledgeImage)))
	mux.Handle("POST /api/contracts/{id}/strict", auth.WithUser(http.HandlerFunc(contract.HandleSetStrict)))
	mux.Handle("POST /api/contracts/{id}/abandon", auth.WithUser(http.HandlerFunc(contract.HandleAbandon)))
	mux.Handle("POST /api/contracts/{id}/concede", auth.WithUser(http.HandlerFunc(contract.HandleConcede)))
	mux.Handle("POST /api/contracts/{id}/extension", auth.WithUser(http.HandlerFunc(contract.HandleUseExtension)))
	mux.Handle("POST /api/contracts/{id}/checkins", auth.WithUser(http.HandlerFunc(contract.HandleCheckin)))
	mux.Handle("DELETE /api/contracts/{id}/checkins/{key}", auth.WithUser(http.HandlerFunc(contract.HandleCancelCheckin)))
	mux.Handle("GET /api/contracts/{id}/ledger", auth.WithUser(http.HandlerFunc(contract.HandleGetLedger)))
	mux.Handle("PUT /api/contracts/{id}/ledger/{date}", auth.WithUser(http.HandlerFunc(contract.HandlePutLedgerEntry)))
	mux.Handle("DELETE /api/contracts/{id}/ledger/{date}", auth.WithUser(http.HandlerFunc(contract.HandleDeleteLedgerEntry)))
	mux.Handle("POST /api/contracts/{id}/goals", auth.WithUser(http.HandlerFunc(contract.HandleAddGoal)))
	mux.Handle("PATCH /api/contracts/{id}/goals/{key}", auth.WithUser(http.HandlerFunc(contract.HandleUpdateGoal)))
	mux.Handle("DELETE /api/contracts/{id}/goals/{key}", auth.WithUser(http.HandlerFunc(contract.HandleDeleteGoal)))
	mux.Handle("POST /api/contracts/{id}/settlement", auth.WithUser(http.HandlerFunc(contract.HandleSettlement)))
	mux.Handle("GET /api/contracts/{id}/settlement", auth.WithUser(http.HandlerFunc(contract.HandleGetSettlement)))
	mux.Handle("POST /api/contracts/{id}/supervisor", auth.WithUser(http.HandlerFunc(contract.HandleCreateSupervisor)))
	mux.Handle("GET /api/contracts/{id}/shares", auth.RequireUser(http.HandlerFunc(contract.HandleListContractShares)))
	mux.Handle("POST /api/contracts/{id}/shares", auth.RequireUser(http.HandlerFunc(contract.HandleShareContract)))
	mux.Handle("DELETE /api/contracts/{id}/shares/{userId}", auth.RequireUser(http.HandlerFunc(contract.HandleUnshareContract)))
	mux.Handle("GET /api/supervised", auth.RequireUser(http.HandlerFunc(contract.HandleListSupervised)))
	mux.Handle("GET /api/supervised/{id}", auth.RequireUser(http.HandlerFunc(contract.HandleSupervisedView)))
	mux.Handle("GET /api/mutual", auth.RequireUser(http.HandlerFunc(mutual.HandleGetMutual)))
	mux.Handle("POST /api/mutual/invites", auth.RequireUser(http.HandlerFunc(mutual.HandleInviteMutual)))
	mux.Handle("POST /api/mutual/invites/{id}/accept", auth.RequireUser(http.HandlerFunc(mutual.HandleAcceptMutualInvite)))
	mux.Handle("POST /api/mutual/invites/{id}/decline", auth.RequireUser(http.HandlerFunc(mutual.HandleDeclineMutualInvite)))
	mux.Handle("DELETE /api/mutual/invites/{id}", auth.RequireUser(http.HandlerFunc(mutual.HandleCancelMutualInvite)))
	mux.Handle("POST /api/mutual/end", auth.RequireUser(http.HandlerFunc(mutual.HandleEndMutual)))
	mux.Handle("GET /api/mutual/pending", auth.RequireUser(http.HandlerFunc(mutual.HandleListPendingApprovals)))
	mux.Handle("POST /api/mutual/checkins/decisions", auth.RequireUser(http.HandlerFunc(mutual.HandleDecideCheckins)))
	mux.HandleFunc("GET /api/share/{token}", contract.HandleSharedView)
}
