package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shod/memortex/internal/config"
	"github.com/shod/memortex/internal/mcpserver"
	"github.com/shod/memortex/pkg/apiproto"
)

// daemonLayout builds a temp config and data folder with api.token.
func daemonLayout(t *testing.T) config.Config {
	t.Helper()
	root := t.TempDir()
	cfg := config.Config{
		ConfigPath: filepath.Join(root, "cfg", "config.toml"),
		DataDir:    filepath.Join(root, "data"),
	}
	writeDaemonFile(t, config.TokenPath(cfg.ConfigPath), "tok-test\n")
	return cfg
}

func writeDaemonFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeDaemonRunJSON(t *testing.T, cfg config.Config, addr string) {
	t.Helper()
	writeDaemonFile(t, config.RunInfoPath(cfg.DataDir), fmt.Sprintf(`{"pid":1,"api_addr":%q}`, addr))
}

// outcomeServer starts a test server for POST /outcomes with a fixed answer.
func outcomeServer(t *testing.T, status int, body any, got *apiproto.OutcomeRequest) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/outcomes" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if got != nil {
			_ = json.NewDecoder(r.Body).Decode(got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}

func sampleOutcome() mcpserver.OutcomeInput {
	return mcpserver.OutcomeInput{
		Project:   "acme-store",
		Summary:   "Added the tool",
		Decisions: []mcpserver.OutcomeDecision{{Text: "Use HTTP", Reason: "simple"}},
		Rejected:  []mcpserver.OutcomeRejected{{Option: "Direct DB", Reason: "single writer"}},
		Problems:  []mcpserver.OutcomeProblem{{Problem: "Port busy", Fix: "port 0"}},
		Tags:      []string{"mcp"},
	}
}

func TestMCPDaemonRecordOutcomeSuccess(t *testing.T) {
	cfg := daemonLayout(t)
	var got apiproto.OutcomeRequest
	addr := outcomeServer(t, http.StatusCreated,
		apiproto.OutcomeAnswer{OutcomeCardID: 7, DecisionCardIDs: []int64{8}}, &got)
	writeDaemonRunJSON(t, cfg, addr)

	res, err := newMCPDaemon(cfg).RecordOutcome(context.Background(), sampleOutcome())
	if err != nil {
		t.Fatal(err)
	}
	want := mcpserver.OutcomeResult{OutcomeCardID: 7, DecisionCardIDs: []int64{8}}
	if !reflect.DeepEqual(res, want) {
		t.Fatalf("result = %+v, want %+v", res, want)
	}
	wantReq := apiproto.OutcomeRequest{
		Project:   "acme-store",
		Summary:   "Added the tool",
		Decisions: []apiproto.OutcomeDecision{{Text: "Use HTTP", Reason: "simple"}},
		Rejected:  []apiproto.OutcomeRejected{{Option: "Direct DB", Reason: "single writer"}},
		Problems:  []apiproto.OutcomeProblem{{Problem: "Port busy", Fix: "port 0"}},
		Tags:      []string{"mcp"},
	}
	if !reflect.DeepEqual(got, wantReq) {
		t.Fatalf("request = %+v, want %+v", got, wantReq)
	}
}

func TestMCPDaemonRecordOutcomeDuplicate(t *testing.T) {
	cfg := daemonLayout(t)
	addr := outcomeServer(t, http.StatusOK,
		apiproto.OutcomeAnswer{OutcomeCardID: 7, Duplicate: true}, nil)
	writeDaemonRunJSON(t, cfg, addr)

	res, err := newMCPDaemon(cfg).RecordOutcome(context.Background(), sampleOutcome())
	if err != nil {
		t.Fatal(err)
	}
	if !res.Duplicate || res.OutcomeCardID != 7 {
		t.Fatalf("result = %+v, want duplicate of card 7", res)
	}
}

func TestMCPDaemonRecordOutcomeErrors(t *testing.T) {
	apiErr := func(code, msg string, fields ...apiproto.FieldProblem) apiproto.ErrorBody {
		return apiproto.ErrorBody{Error: apiproto.APIError{Code: code, Message: msg, Fields: fields}}
	}
	tests := []struct {
		name       string
		status     int
		body       any
		wantCode   string
		wantReason string
		wantFields []mcpserver.FieldProblem
	}{
		{
			name:       "bad request with fields",
			status:     http.StatusBadRequest,
			body:       apiErr(apiproto.CodeBadRequest, "invalid", apiproto.FieldProblem{Name: "summary", Problem: "is required"}),
			wantCode:   "bad_request",
			wantFields: []mcpserver.FieldProblem{{Name: "summary", Problem: "is required"}},
		},
		{
			name:       "unauthorized is unavailable",
			status:     http.StatusUnauthorized,
			body:       apiErr(apiproto.CodeUnauthorized, "no"),
			wantCode:   "unavailable",
			wantReason: "the API rejected the token",
		},
		{
			name:       "503 unavailable has a reason",
			status:     http.StatusServiceUnavailable,
			body:       apiErr(apiproto.CodeUnavailable, "no outcome recorder"),
			wantCode:   "unavailable",
			wantReason: "the daemon answered 503",
		},
		{
			name:     "internal keeps its code",
			status:   http.StatusInternalServerError,
			body:     apiErr(apiproto.CodeInternal, "boom"),
			wantCode: "internal",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := daemonLayout(t)
			writeDaemonRunJSON(t, cfg, outcomeServer(t, tc.status, tc.body, nil))

			_, err := newMCPDaemon(cfg).RecordOutcome(context.Background(), sampleOutcome())
			var de *mcpserver.DaemonError
			if !errors.As(err, &de) {
				t.Fatalf("error = %v, want *DaemonError", err)
			}
			if de.Code != tc.wantCode || de.Reason != tc.wantReason {
				t.Fatalf("code/reason = %q/%q, want %q/%q", de.Code, de.Reason, tc.wantCode, tc.wantReason)
			}
			if !reflect.DeepEqual(de.Fields, tc.wantFields) {
				t.Fatalf("fields = %+v, want %+v", de.Fields, tc.wantFields)
			}
		})
	}
}

func TestMCPDaemonNoRunInfo(t *testing.T) {
	cfg := daemonLayout(t)
	_, err := newMCPDaemon(cfg).RecordOutcome(context.Background(), sampleOutcome())
	if !errors.Is(err, mcpserver.ErrDaemonNotRunning) {
		t.Fatalf("error = %v, want ErrDaemonNotRunning", err)
	}
}

func TestMCPDaemonConnectionRefused(t *testing.T) {
	cfg := daemonLayout(t)
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	writeDaemonRunJSON(t, cfg, addr)

	_, err = newMCPDaemon(cfg).RecordOutcome(context.Background(), sampleOutcome())
	if !errors.Is(err, mcpserver.ErrDaemonNotRunning) {
		t.Fatalf("error = %v, want ErrDaemonNotRunning", err)
	}
}

func TestMCPDaemonStartedLaterIsFound(t *testing.T) {
	cfg := daemonLayout(t)
	d := newMCPDaemon(cfg)

	if _, err := d.RecordOutcome(context.Background(), sampleOutcome()); !errors.Is(err, mcpserver.ErrDaemonNotRunning) {
		t.Fatalf("first call error = %v, want ErrDaemonNotRunning", err)
	}

	writeDaemonRunJSON(t, cfg, outcomeServer(t, http.StatusCreated, apiproto.OutcomeAnswer{OutcomeCardID: 3}, nil))
	res, err := d.RecordOutcome(context.Background(), sampleOutcome())
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if res.OutcomeCardID != 3 {
		t.Fatalf("card id = %d, want 3", res.OutcomeCardID)
	}
}

// TestMCPDaemonRecordNote checks the request, the answer and the error mapping
// of RecordNote.
//
// @created-by T014
// @spec FR-004
func TestMCPDaemonRecordNote(t *testing.T) {
	in := mcpserver.NoteInput{Text: "Use WAL", Type: "decision", Reason: "speed", Project: "acme-store", Tags: []string{"db"}}

	t.Run("success", func(t *testing.T) {
		cfg := daemonLayout(t)
		var got apiproto.NoteRequest
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/notes" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer tok-test" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&got)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(apiproto.NoteAnswer{CardID: 5, Type: "decision", Project: "acme-store", Duplicate: true})
		}))
		t.Cleanup(srv.Close)
		writeDaemonRunJSON(t, cfg, strings.TrimPrefix(srv.URL, "http://"))

		res, err := newMCPDaemon(cfg).RecordNote(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		want := mcpserver.NoteResult{CardID: 5, Type: "decision", Project: "acme-store", Duplicate: true}
		if res != want {
			t.Fatalf("result = %+v, want %+v", res, want)
		}
		wantReq := apiproto.NoteRequest{Text: "Use WAL", Type: "decision", Reason: "speed", Project: "acme-store", Tags: []string{"db"}}
		if !reflect.DeepEqual(got, wantReq) {
			t.Fatalf("request = %+v, want %+v", got, wantReq)
		}
	})
	t.Run("not running", func(t *testing.T) {
		_, err := newMCPDaemon(daemonLayout(t)).RecordNote(context.Background(), in)
		if !errors.Is(err, mcpserver.ErrDaemonNotRunning) {
			t.Fatalf("error = %v, want ErrDaemonNotRunning", err)
		}
	})
	t.Run("bad request with fields", func(t *testing.T) {
		cfg := daemonLayout(t)
		writeDaemonRunJSON(t, cfg, outcomeServerAt(t, "/notes", http.StatusBadRequest,
			`{"error":{"code":"bad_request","message":"x","fields":[{"name":"text","problem":"is required"}]}}`))
		_, err := newMCPDaemon(cfg).RecordNote(context.Background(), in)
		var de *mcpserver.DaemonError
		if !errors.As(err, &de) || de.Code != apiproto.CodeBadRequest {
			t.Fatalf("error = %v, want DaemonError bad_request", err)
		}
		wantFields := []mcpserver.FieldProblem{{Name: "text", Problem: "is required"}}
		if !reflect.DeepEqual(de.Fields, wantFields) {
			t.Fatalf("fields = %+v, want %+v", de.Fields, wantFields)
		}
	})
	t.Run("unavailable", func(t *testing.T) {
		cfg := daemonLayout(t)
		writeDaemonRunJSON(t, cfg, outcomeServerAt(t, "/notes", http.StatusServiceUnavailable,
			`{"error":{"code":"unavailable","message":"x"}}`))
		_, err := newMCPDaemon(cfg).RecordNote(context.Background(), in)
		var de *mcpserver.DaemonError
		if !errors.As(err, &de) || de.Code != apiproto.CodeUnavailable || de.Reason != "the daemon answered 503" {
			t.Fatalf("error = %v, want DaemonError unavailable with reason", err)
		}
	})
}

// TestMCPDaemonRateCard checks the request, the answer and the error mapping
// of RateCard.
//
// @created-by T030
// @spec FR-001
func TestMCPDaemonRateCard(t *testing.T) {
	in := mcpserver.RateInput{CardID: 9, Verdict: "wrong", Reason: "old", Source: "agent", Client: "claude-code"}

	t.Run("success", func(t *testing.T) {
		cfg := daemonLayout(t)
		var got apiproto.FeedbackRequest
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/feedback" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer tok-test" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&got)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(apiproto.FeedbackAnswer{CardID: 9, Duplicate: true, Useful: 2, Wrong: 1})
		}))
		t.Cleanup(srv.Close)
		writeDaemonRunJSON(t, cfg, strings.TrimPrefix(srv.URL, "http://"))

		res, err := newMCPDaemon(cfg).RateCard(context.Background(), in)
		if err != nil {
			t.Fatal(err)
		}
		want := mcpserver.RateResult{CardID: 9, Duplicate: true, Useful: 2, Wrong: 1}
		if res != want {
			t.Fatalf("result = %+v, want %+v", res, want)
		}
		wantReq := apiproto.FeedbackRequest{CardID: 9, Verdict: "wrong", Reason: "old", Source: "agent", Client: "claude-code"}
		if got != wantReq {
			t.Fatalf("request = %+v, want %+v", got, wantReq)
		}
	})
	t.Run("not running", func(t *testing.T) {
		_, err := newMCPDaemon(daemonLayout(t)).RateCard(context.Background(), in)
		if !errors.Is(err, mcpserver.ErrDaemonNotRunning) {
			t.Fatalf("error = %v, want ErrDaemonNotRunning", err)
		}
	})
	t.Run("card not found", func(t *testing.T) {
		cfg := daemonLayout(t)
		writeDaemonRunJSON(t, cfg, outcomeServerAt(t, "/feedback", http.StatusNotFound,
			`{"error":{"code":"card_not_found","message":"x"}}`))
		_, err := newMCPDaemon(cfg).RateCard(context.Background(), in)
		var de *mcpserver.DaemonError
		if !errors.As(err, &de) || de.Code != apiproto.CodeCardNotFound {
			t.Fatalf("error = %v, want DaemonError card_not_found", err)
		}
	})
	t.Run("bad request with fields", func(t *testing.T) {
		cfg := daemonLayout(t)
		writeDaemonRunJSON(t, cfg, outcomeServerAt(t, "/feedback", http.StatusBadRequest,
			`{"error":{"code":"bad_request","message":"x","fields":[{"name":"verdict","problem":"is invalid"}]}}`))
		_, err := newMCPDaemon(cfg).RateCard(context.Background(), in)
		var de *mcpserver.DaemonError
		if !errors.As(err, &de) || de.Code != apiproto.CodeBadRequest {
			t.Fatalf("error = %v, want DaemonError bad_request", err)
		}
		wantFields := []mcpserver.FieldProblem{{Name: "verdict", Problem: "is invalid"}}
		if !reflect.DeepEqual(de.Fields, wantFields) {
			t.Fatalf("fields = %+v, want %+v", de.Fields, wantFields)
		}
	})
}

// TestMCPDaemonReportFailure checks the report path and the error mapping.
//
// @created-by T055
// @spec FR-052
func TestMCPDaemonReportFailure(t *testing.T) {
	f := mcpserver.Failure{Tool: "search", At: time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC), Error: "boom"}

	t.Run("sent", func(t *testing.T) {
		cfg := daemonLayout(t)
		var got apiproto.MCPFailureReport
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/mcp/failures" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer tok-test" {
				http.NotFound(w, r)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&got)
			w.WriteHeader(http.StatusNoContent)
		}))
		t.Cleanup(srv.Close)
		writeDaemonRunJSON(t, cfg, strings.TrimPrefix(srv.URL, "http://"))
		if err := newMCPDaemon(cfg).ReportFailure(context.Background(), f); err != nil {
			t.Fatalf("ReportFailure: %v", err)
		}
		if got.Tool != "search" || got.Error != "boom" || !got.At.Equal(f.At) {
			t.Fatalf("report = %+v", got)
		}
	})
	t.Run("not running", func(t *testing.T) {
		err := newMCPDaemon(daemonLayout(t)).ReportFailure(context.Background(), f)
		if !errors.Is(err, mcpserver.ErrDaemonNotRunning) {
			t.Fatalf("error = %v, want ErrDaemonNotRunning", err)
		}
	})
	t.Run("api error", func(t *testing.T) {
		cfg := daemonLayout(t)
		writeDaemonRunJSON(t, cfg, outcomeServerAt(t, "/mcp/failures", http.StatusServiceUnavailable,
			`{"error":{"code":"unavailable","message":"x"}}`))
		var de *mcpserver.DaemonError
		err := newMCPDaemon(cfg).ReportFailure(context.Background(), f)
		if !errors.As(err, &de) || de.Code != apiproto.CodeUnavailable {
			t.Fatalf("error = %v, want DaemonError unavailable", err)
		}
	})
}

// outcomeServerAt starts a server that answers path with a fixed status and body.
//
// @created-by T055
func outcomeServerAt(t *testing.T, path string, status int, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return strings.TrimPrefix(srv.URL, "http://")
}
