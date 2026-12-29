// routes.go — every HTTP route and what its caller needs (D83). The table is
// the single place access is declared: guard() resolves the caller and, for a
// route on one run, its access to that run's root before the handler runs.
package main

import (
	"context"
	"fmt"
	"net/http"

	xbin "github.com/xbin-dev/xbin/sdk"
)

// need is what a route asks of its caller.
type need int

const (
	needAny         need = iota // any caller but cron; the handler filters by access
	needStart                   // may start runs: a person, an element, the system
	needViewer                  // may see the run
	needParticipant             // may talk to it and steer it
	needOwner                   // may rename, share or delete it
	needUser                    // a person (joining a shared conversation)
	needManager                 // may change what the whole tile does
	needAutomation              // an automation's own routes; the handler checks ownership
	needCron                    // cron or the system
	needSelf                    // the tile itself
)

type routeDef struct {
	pattern string
	need    need
	h       http.HandlerFunc
}

func routeTable() []routeDef {
	return []routeDef{
		{"GET /me", needAny, handleMe},
		{"GET /runs", needAny, handleListRuns},
		{"GET /conversations", needAny, handleConversations},
		{"GET /needs", needAny, handleNeeds},
		{"GET /asks/recent", needAny, handleRecentAsks}, // what the caller last asked to start one (conv_filters.go)
		{"GET /card", needAny, handleCard},              // the mobile screens' card (card.go, D350)
		{"PATCH /runs/{id}", needViewer, handlePatchRun},
		{"POST /runs/{id}/read", needViewer, handleRead},
		{"GET /runs/{id}/members", needViewer, handleMembers},
		{"POST /runs/{id}/members", needOwner, handleAddMember},
		{"DELETE /runs/{id}/members/{user}", needViewer, handleRemoveMember},
		{"POST /runs/{id}/links", needOwner, handleNewLink},
		{"DELETE /runs/{id}/links/{lid}", needOwner, handleRevokeLink},
		{"POST /join", needUser, handleJoin},
		{"GET /automations", needAny, handleAutomations},
		{"GET /automations/{kind}/{aid}", needAny, handleAutomation},
		{"GET /automations/{kind}/{aid}/runs", needAny, handleAutomationRuns},
		{"POST /automations/{kind}/{aid}/read", needAny, handleAutomationRead},
		{"POST /automations/{kind}/{aid}/reset", needAny, handleAutomationReset},
		{"POST /runs", needStart, withAskSandbox(handleNewRun)},
		{"POST /ask", needStart, withAskSandbox(handleAsk)},
		{"PUT /ask/upload", needStart, handleAskUpload},
		{"GET /runs/{id}", needViewer, handleGetRun},
		{"GET /runs/{id}/view", needViewer, handleView},
		{"GET /runs/{id}/stream", needViewer, handleStream},
		{"GET /stream", needAny, handleStream},
		{"DELETE /runs/{id}", needOwner, handleDeleteRun},
		{"POST /runs/{id}/message", needParticipant, handleMessage},
		{"POST /runs/{id}/answer", needParticipant, handleMessage},
		{"DELETE /runs/{id}/inbox/{iid}", needParticipant, handleRemoveQueued},
		{"POST /runs/{id}/approve", needParticipant, handleApprove},
		{"POST /runs/{id}/unfinished/dismiss", needParticipant, handleDismissUnfinished},   // the judge's mark (judge.go, D198)
		{"POST /runs/{id}/unfinished/continue", needParticipant, handleContinueUnfinished}, // …taken up: Go on (needs_acts.go, D428)
		{"DELETE /runs/{id}/grants/{cap}", needOwner, handleRevokeGrant},
		{"POST /runs/{id}/interrupt", needParticipant, handleInterrupt},
		{"POST /runs/{id}/cancel", needParticipant, handleCancel},
		{"GET /runs/{id}/tree", needViewer, handleRunTree},
		{"GET /runs/{id}/asks", needViewer, handleAsks}, // the task ledger, read-only (D133)
		{"GET /halt", needAny, handleHaltGet},
		{"PUT /halt", needManager, handleHaltPut},
		{"POST /runs/{id}/resume", needParticipant, handleResume},
		{"POST /runs/{id}/compact", needParticipant, handleCompact},
		{"PUT /runs/{id}/memory", needParticipant, handleMemoryPut},
		{"DELETE /runs/{id}/memory", needParticipant, handleMemoryDelete},
		// Session files: metadata and content are separate routes.
		{"GET /runs/{id}/files", needViewer, handleFilesList},
		{"GET /runs/{id}/file", needViewer, handleFileGet},
		{"PUT /runs/{id}/file", needParticipant, handleFilePut},
		{"DELETE /runs/{id}/file", needParticipant, handleFileDelete},
		// its versions, and a delete taken back (files_trash.go)
		{"GET /runs/{id}/file/versions", needViewer, handleFileVersions},
		{"POST /runs/{id}/file/restore", needParticipant, handleFileRestore},
		// Attachments: the raw body in, metadata in the query string (the tile is
		// a sandboxed opaque origin; no custom headers pass the gateway's CORS).
		{"PUT /runs/{id}/upload", needParticipant, handleUpload},
		{"GET /runs/{id}/raw", needViewer, handleRaw},
		// Downloads (D207, files_http.go): one file as an attachment — path-
		// shaped, for a report's file links below a path ticket — and a zip.
		{"GET /runs/{id}/dl/{path...}", needViewer, handleDownload},
		{"GET /runs/{id}/zip", needViewer, handleZip},
		{"GET /runs/{id}/thumb", needViewer, handleThumb},
		{"GET /runs/{id}/sheet", needViewer, handleSheet}, // a workbook to look at (sheet_http.go, D442)
		{"GET /runs/{id}/pages", needViewer, handlePages}, // a PDF to look at: its pages' sizes (files_pages.go)
		{"GET /runs/{id}/page", needViewer, handlePage},   // …and one of them as a picture
		{"GET /runs/{id}/drawn", needViewer, handleDrawn}, // a Word document or a deck as a page to look at (drawn_http.go, D442)
		{"GET /config", needManager, handleGetConfig},
		{"PUT /config", needManager, handlePutConfig},
		{"PATCH /config", needManager, handlePatchConfig}, // one change of it (config_patch.go)
		{"GET /features", needAny, handleFeatures},
		{"GET /models", needAny, handleModels},
		{"GET /classes", needAny, handleGetClasses},
		{"PUT /classes", needManager, handlePutClasses},
		{"GET /schedules", needAny, handleListSchedules},
		{"POST /schedules", needStart, handleNewSchedule},
		{"PUT /schedules/{id}", needAutomation, handleUpdateSchedule},
		{"DELETE /schedules/{id}", needAutomation, handleDeleteSchedule},
		{"POST /schedules/{id}/fire", needCron, handleFireSchedule},
		{"POST /schedules/{id}/trigger", needAutomation, handleFireSchedule},
		{"GET /skills", needAny, handleListSkills},
		{"PUT /skills", needManager, handleSaveSkill},
		{"DELETE /skills/{name}", needManager, handleDeleteSkill},
		{"POST /runs/{id}/learn", needParticipant, handleLearn},
		// Chat channels (D86): the owner's side. The adapters' own routes
		// (/adapter/*) are mounted apart, for the channel role (channels.go).
		{"POST /channels/{id}/claim", needManager, handleChannelClaim},
		{"PUT /channels/{id}", needAutomation, handleChannelUpdate},
		{"DELETE /channels/{id}", needAutomation, handleChannelDelete},
		{"GET /channels/{id}/peers", needAutomation, handleChannelPeers},
		{"POST /channels/{id}/pair", needAutomation, handleChannelPair},
		{"PUT /channels/{id}/peers/{peer}", needAutomation, handleChannelPeerPut},
		{"DELETE /channels/{id}/peers/{peer}", needAutomation, handleChannelPeerDelete},
		{"GET /channels/{id}/sessions", needAutomation, handleChannelSessions},
		{"POST /channels/{id}/sessions/reset", needAutomation, handleChannelSessionReset},
		{"GET /channels/{id}/outbox", needAutomation, handleChannelOutbox},
		{"POST /channels/{id}/outbox/{oid}/retry", needAutomation, handleChannelRetry},
		// Event triggers (D87). The bus delivery route and the adapters' push
		// route are mounted apart (channels.go adapterRoutes).
		{"GET /triggers/unmatched", needManager, handleUnmatched},
		{"POST /triggers", needStart, handleNewTrigger},
		{"PUT /triggers/{id}", needAutomation, handleUpdateTrigger},
		{"DELETE /triggers/{id}", needAutomation, handleDeleteTrigger},
		{"POST /triggers/{id}/test", needAutomation, handleTestTrigger},
		{"GET /triggers/{id}/events", needAutomation, handleTriggerEvents},
		// A partitioned agent's global instance: people's private triggers
		// (trigger_registry.go) and their usage totals (usage.go).
		{"POST /triggers/registry", needUser, handleRegistryPut},
		{"DELETE /triggers/registry/{name}", needUser, handleRegistryDelete},
		{"GET /usage", needManager, handleUsage},
		{"POST /tick", needCron, handleTick},
		{"GET /engine/hold", needSelf, handleHold},
		{"GET /health", needAny, handleHealth}, // partition_routes.go
	}
}

// routes registers the table. Every route is admin-only at the platform
// level (the tile itself and its owner); who the human behind a call is, and
// what they may do with a run, is decided here.
func routes(mux *http.ServeMux) {
	homeRoutes(mux)   // a partitioned agent's copies between homes (homes.go); none unpartitioned
	hostedRoutes(mux) // non-secure (hosted) conversations and copies into shared ones (hosted.go); none unpartitioned
	// a partitioned agent's global instance only: moves out of the shared
	// space (homes_move.go), a handoff's files too large for its mail
	// (handoff_fetch.go)
	moveRoutes(mux)
	fetchRoutes(mux)
	table := append(append(append(append(append(append(routeTable(), sandboxRoutes()...), liveRoutes()...), probeRoutes()...), harnessRoutes()...),
		harnessRelayRoutes()...), append(harnessAPIRoutes(), signinRoutes()...)...)
	for _, more := range routeTables { // each feature's own table, registered from its init() (projects_seams.go)
		table = append(table, more()...)
	}
	for _, rt := range table {
		// agentRole is RoleFunc("admin") unless partitioned (partition_routes.go);
		// hostedRoute serves a hosted conversation's routes from team at global (hosted_serve.go)
		mux.Handle(rt.pattern, agentRole(hostedRoute(rt.pattern, rt.need, guard(rt.need, partitionRoute(rt.pattern, rt.h)))))
	}
	mailboxRoutes(mux) // partition mail's doorbell (mailbox.go)
	wsRoutes(mux)      // a workspace agent's own routes (ws_routes.go); none outside workspace mode
}

type ctxKey int

const (
	whoKey ctxKey = iota
	levelKey
)

// guard enforces a route's need before its handler runs, and hands the
// resolved caller (and, for a route on one run, their access to it) down in
// the request context. A run the caller may not see is a 404 — its existence
// is nobody else's business; one they see but may not change is a 403.
func guard(n need, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		notePartitionID(r) // a person's partition learns its id (mode.go)
		c := principal(r)
		deny := func(msg string) { xbin.WriteError(w, http.StatusForbidden, msg) }
		switch {
		case c.kind == whoNone:
			deny("no caller identity")
			return
		case n == needSelf:
			if c.kind != whoSystem {
				deny("only the tile itself")
				return
			}
		case n == needCron:
			if c.kind != whoCron && c.kind != whoSystem {
				deny("only the scheduler")
				return
			}
		case c.kind == whoCron:
			deny("the scheduler may only fire schedules")
			return
		case n == needManager:
			if !c.manager() {
				deny("changing the agent's settings needs write access to this tile")
				return
			}
		case n == needUser:
			if c.kind != whoUser {
				deny("only a person can join a conversation")
				return
			}
		}
		ctx := context.WithValue(r.Context(), whoKey, c)
		if want := needLevel(n); want > lvNone {
			_, lv, err := agent.runAccess(c, pathID(r))
			if err != nil || lv == lvNone {
				xbin.WriteError(w, http.StatusNotFound, "no such run")
				return
			}
			if lv < want {
				deny(fmt.Sprintf("you are a %s of this conversation; that needs %s", lv, want))
				return
			}
			ctx = context.WithValue(ctx, levelKey, lv)
		}
		h(w, r.WithContext(ctx))
	}
}

func needLevel(n need) level {
	switch n {
	case needViewer:
		return lvViewer
	case needParticipant:
		return lvParticipant
	case needOwner:
		return lvOwner
	}
	return lvNone
}

// callerOf is the caller guard resolved. Handlers reached without the guard
// exist only in tests, which call them directly: those act as the system.
func callerOf(r *http.Request) who {
	if c, ok := r.Context().Value(whoKey).(who); ok {
		return c
	}
	if c := principal(r); c.kind != whoNone {
		return c
	}
	return who{kind: whoSystem}
}

// levelOf is the caller's access to the route's run (guarded routes on one
// run only; lvSystem outside them).
func levelOf(r *http.Request) level {
	if l, ok := r.Context().Value(levelKey).(level); ok {
		return l
	}
	return lvSystem
}
