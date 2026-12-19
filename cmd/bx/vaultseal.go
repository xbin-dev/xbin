package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// vaultSeal is `bx vault seal`: the seal's answer, and an error for what it
// could not end — a home's hold, a resource's decrypted view.
func vaultSeal() error {
	var out struct {
		EndedSessions  int      `json:"endedSessions"`
		HomesError     string   `json:"homesError"`
		HomesStuck     []string `json:"homesStuck"`
		ResourcesError string   `json:"resourcesError"`
	}
	// a seal ends the sessions on encrypted homes and their servers —
	// every account at once, a minute and a half at the most — after
	// it has sealed the barrier, which is its first step
	apiTimeout = sealTimeout
	if err := apiJSON("POST", "/api/xbin/vault-seal", map[string]any{}, &out); err != nil {
		if os.IsTimeout(err) || errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("xbind did not answer within %s: the vault IS sealed — its key is dropped first, before anything else — but the encrypted homes may still be closing; `bx homes status` and GET /alerts say whether one could not be closed (%v)", apiTimeout, err)
		}
		return err
	}
	fmt.Println("vault sealed")
	if out.EndedSessions > 0 {
		fmt.Printf("%d session(s) on encrypted homes ended\n", out.EndedSessions)
	}
	var errs []error
	if out.HomesError != "" {
		// the barrier is sealed; a home's hold that would not end may
		// still hold that home's key (D254)
		errs = append(errs, fmt.Errorf("not every encrypted home could be closed (%s): %s", strings.Join(out.HomesStuck, ", "), out.HomesError))
	}
	if out.ResourcesError != "" {
		// a resource's decrypted view that would not end may still be
		// readable, its key in its gocryptfs's memory
		errs = append(errs, fmt.Errorf("not every resource's decrypted view could be ended: %s", out.ResourcesError))
	}
	return errors.Join(errs...)
}
