// config_patch.go — PATCH /config: one change of the agent's settings, taken
// into what is stored now. The settings page saves each field as it is
// changed; PUT /config replaces the whole config, so two people's (or two
// windows') changes made from the same reading undid each other. Here the
// reading, the merge and the write are one transaction.
package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	xbin "github.com/xbin-dev/xbin/sdk"
)

var (
	errConfigShape  = errors.New("bad config")
	errConfigTooBig = errors.New("the config is too big for a partitioned agent's shared settings (900 KiB at most)")
)

// cleanDefaults makes cfg fit to be the agent's defaults: what is a
// conversation's own goes, and a bad idleCompactAfter is refused.
func cleanDefaults(cfg *Config) error {
	cfg.Sandbox, cfg.Attached, cfg.HeldInternal = nil, nil, false // a conversation's own, never a default
	cfg.Engine, cfg.Harness, cfg.Project, cfg.CodeRead, cfg.Analysis = "", nil, nil, nil, nil
	cfg.Fork, cfg.Answer = nil, nil
	if _, _, err := parseIdleAfter(cfg.IdleCompactAfter); err != nil { // idle_compact.go
		return errors.New("idleCompactAfter: " + err.Error())
	}
	cfg.IdleCompactAfter = strings.ToLower(strings.TrimSpace(cfg.IdleCompactAfter))
	return nil
}

// dropNamedLists empties the lists the patch names, so that they are
// replaced as wholes: encoding/json decodes a list's items over the ones that
// are there, and a new MCP server in the place of another would keep the
// headers, a credential, that the patch didn't name.
func dropNamedLists(cfg *Config, patch []byte) error {
	var named map[string]json.RawMessage
	if err := json.Unmarshal(patch, &named); err != nil {
		return err
	}
	for k := range named { // (a field's name is matched as the decoder matches it: in any case)
		switch strings.ToLower(k) {
		case "mcp":
			cfg.MCP = nil
		case "deny":
			cfg.Deny = nil
		}
	}
	return nil
}

// handlePatchConfig merges a partial config into the stored one: a field
// that is there replaces its own, `models` and `features` by their keys, a
// list as a whole; every other field stays as it is stored. It answers the
// whole config, as GET does.
func handlePatchConfig(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 8<<20))
	if err != nil {
		xbin.WriteError(w, http.StatusBadRequest, "reading the body: "+err.Error())
		return
	}
	var refused error
	var cfg Config
	err = agent.db.Tx(func(t *DB) error {
		cfg = parseConfig(t.getSetting("config"))
		// decoding into the stored config is the merge (encoding/json: a struct's fields and a map's keys that aren't named keep theirs)
		if dropNamedLists(&cfg, body) != nil || json.Unmarshal(body, &cfg) != nil {
			refused = errConfigShape
		} else {
			refused = cleanDefaults(&cfg)
		}
		if refused != nil {
			return refused
		}
		b, _ := json.Marshal(cfg)
		if confTooBig(b) { // conf.go: a partitioned agent mirrors it into a kv value
			refused = errConfigTooBig
			return refused
		}
		return t.putSetting("config", string(b))
	})
	if refused != nil {
		xbin.WriteError(w, http.StatusBadRequest, refused.Error())
		return
	}
	if err != nil {
		xbin.WriteError(w, http.StatusInternalServerError, err.Error())
		return
	}
	cfg = parseConfig(agent.db.getSetting("config")) // as GET answers it: an emptied limit as its default
	agent.eng.gate.setLimit(gateLimit(cfg))          // the model-call limit bounds the process: read live, as PUT does
	xbin.WriteJSON(w, http.StatusOK, cfg)
}
