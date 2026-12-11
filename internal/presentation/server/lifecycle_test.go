// Package server internal tests for MCP lifecycle: resource subscription
// wiring and outbound notification emission. These live in-package because they
// exercise unexported handlers and server fields directly.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rs/zerolog"

	"github.com/telemetryflow/telemetryflow-go-mcp/internal/domain/aggregates"
	vo "github.com/telemetryflow/telemetryflow-go-mcp/internal/domain/valueobjects"
)

// newTestServer builds a minimal Server wired to an in-memory output buffer and
// an initialized session, without the full handler/repository stack.
func newTestServer(t *testing.T) (*Server, *bytes.Buffer) {
	t.Helper()
	buf := &bytes.Buffer{}
	session := aggregates.NewSession()
	if err := session.Initialize(&aggregates.ClientInfo{Name: "test", Version: "1.0"}, vo.CurrentMCPProtocolVersion); err != nil {
		t.Fatalf("init session: %v", err)
	}
	srv := &Server{
		logger:         zerolog.Nop(),
		done:           make(chan struct{}),
		writer:         buf,
		currentSession: session,
	}
	return srv, buf
}

func decodeNotifications(t *testing.T, buf *bytes.Buffer) []map[string]interface{} {
	t.Helper()
	var out []map[string]interface{}
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]interface{}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("notification is not valid JSON %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func TestHandleResourcesSubscribe(t *testing.T) {
	ctx := context.Background()

	t.Run("subscribe then unsubscribe", func(t *testing.T) {
		srv, _ := newTestServer(t)
		const uri = "file:///telemetry/logs"

		res, err := srv.handleResourcesSubscribe(ctx, json.RawMessage(`{"uri":"`+uri+`"}`))
		if err != nil {
			t.Fatalf("subscribe: %v", err)
		}
		if _, ok := res.(map[string]interface{}); !ok {
			t.Fatalf("expected empty result object, got %T", res)
		}
		if !srv.currentSession.IsSubscribed(uri) {
			t.Fatal("session should be subscribed after resources/subscribe")
		}

		if _, err := srv.handleResourcesUnsubscribe(ctx, json.RawMessage(`{"uri":"`+uri+`"}`)); err != nil {
			t.Fatalf("unsubscribe: %v", err)
		}
		if srv.currentSession.IsSubscribed(uri) {
			t.Fatal("session should not be subscribed after resources/unsubscribe")
		}
	})

	t.Run("missing uri is invalid params", func(t *testing.T) {
		srv, _ := newTestServer(t)
		if _, err := srv.handleResourcesSubscribe(ctx, json.RawMessage(`{}`)); err == nil {
			t.Fatal("expected error for missing uri")
		}
	})

	t.Run("no session is an error", func(t *testing.T) {
		srv, _ := newTestServer(t)
		srv.currentSession = nil
		if _, err := srv.handleResourcesSubscribe(ctx, json.RawMessage(`{"uri":"x"}`)); err == nil {
			t.Fatal("expected error when session not initialized")
		}
	})
}

func TestDispatchResourcesSubscribe(t *testing.T) {
	srv, _ := newTestServer(t)
	const uri = "file:///telemetry/traces"

	if _, err := srv.dispatchMethod(context.Background(), vo.MethodResourcesSubscribe, json.RawMessage(`{"uri":"`+uri+`"}`)); err != nil {
		t.Fatalf("dispatch subscribe: %v", err)
	}
	if !srv.currentSession.IsSubscribed(uri) {
		t.Fatal("dispatchMethod should route resources/subscribe to the handler")
	}
}

func TestListChangedNotifications(t *testing.T) {
	cases := []struct {
		name   string
		call   func(s *Server) error
		method string
	}{
		{"tools", (*Server).NotifyToolsListChanged, vo.MethodNotificationsToolsListChanged.String()},
		{"prompts", (*Server).NotifyPromptsListChanged, vo.MethodNotificationsPromptsListChanged.String()},
		{"resources", (*Server).NotifyResourcesListChanged, vo.MethodNotificationsResourcesListChanged.String()},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, buf := newTestServer(t)
			if err := tc.call(srv); err != nil {
				t.Fatalf("notify: %v", err)
			}
			notes := decodeNotifications(t, buf)
			if len(notes) != 1 {
				t.Fatalf("expected 1 notification, got %d", len(notes))
			}
			n := notes[0]
			if n["jsonrpc"] != "2.0" {
				t.Errorf("jsonrpc = %v, want 2.0", n["jsonrpc"])
			}
			if n["method"] != tc.method {
				t.Errorf("method = %v, want %s", n["method"], tc.method)
			}
			if _, hasID := n["id"]; hasID {
				t.Error("notifications must not carry an id")
			}
		})
	}
}

func TestNotifyResourceUpdated(t *testing.T) {
	const uri = "file:///telemetry/metrics"

	t.Run("emits only when subscribed", func(t *testing.T) {
		srv, buf := newTestServer(t)
		if err := srv.currentSession.SubscribeResource(uri); err != nil {
			t.Fatalf("subscribe: %v", err)
		}
		if err := srv.NotifyResourceUpdated(uri); err != nil {
			t.Fatalf("notify updated: %v", err)
		}
		notes := decodeNotifications(t, buf)
		if len(notes) != 1 {
			t.Fatalf("expected 1 notification, got %d", len(notes))
		}
		if notes[0]["method"] != vo.MethodNotificationsResourcesUpdated.String() {
			t.Errorf("method = %v", notes[0]["method"])
		}
		params, ok := notes[0]["params"].(map[string]interface{})
		if !ok || params["uri"] != uri {
			t.Errorf("params = %v, want uri=%s", notes[0]["params"], uri)
		}
	})

	t.Run("no-op when not subscribed", func(t *testing.T) {
		srv, buf := newTestServer(t)
		if err := srv.NotifyResourceUpdated(uri); err != nil {
			t.Fatalf("notify updated: %v", err)
		}
		if buf.Len() != 0 {
			t.Errorf("expected no output for unsubscribed resource, got %q", buf.String())
		}
	})
}

func TestSendNotificationShape(t *testing.T) {
	srv, buf := newTestServer(t)
	if err := srv.SendNotification(vo.MethodNotificationsProgress, map[string]interface{}{"progress": 1}); err != nil {
		t.Fatalf("send: %v", err)
	}
	notes := decodeNotifications(t, buf)
	if len(notes) != 1 || notes[0]["method"] != vo.MethodNotificationsProgress.String() {
		t.Fatalf("unexpected notification: %v", notes)
	}
}
