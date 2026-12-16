package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// dumped writes each model request's body into dir before it is served.
func dumped(dir string, next http.Handler) http.Handler {
	var n atomic.Int64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wire := ""
		switch {
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			wire = "chat"
		case strings.HasSuffix(r.URL.Path, "/responses"):
			wire = "responses"
		}
		if wire != "" && r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			_ = os.MkdirAll(dir, 0o755)
			_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d-%s.json", n.Add(1), wire)), body, 0o644)
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		next.ServeHTTP(w, r)
	})
}
