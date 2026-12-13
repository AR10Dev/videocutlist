package mcp

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const lifecycleWait = 3 * time.Second

type lifecycleTool struct {
	entered             chan struct{}
	canceled            chan struct{}
	release             chan struct{}
	releaseOnce         sync.Once
	cancellationOnce    sync.Once
	waitForCancellation bool
}

func newLifecycleTool(waitForCancellation bool) *lifecycleTool {
	return &lifecycleTool{
		entered: make(chan struct{}), canceled: make(chan struct{}), release: make(chan struct{}),
		waitForCancellation: waitForCancellation,
	}
}

func (tool *lifecycleTool) definition() Tool {
	return Tool{
		Name: "hold", Description: "Hold until released.", Permission: PermissionProjectsRead,
		InputSchema: map[string]any{"type": "object", "additionalProperties": false},
		Resource: func(Context, jsontext.Value) (Resource, error) {
			return Resource{ProjectID: "p_seed", ProjectSummary: true}, nil
		},
		Call: func(ctx Context, _ jsontext.Value) (ToolResult, error) {
			close(tool.entered)
			stop := context.AfterFunc(ctx.Request.Context(), func() {
				tool.cancellationOnce.Do(func() { close(tool.canceled) })
			})
			defer stop()
			if tool.waitForCancellation {
				<-ctx.Request.Context().Done()
			}
			<-tool.release
			return ToolResult{Content: []ToolContent{{Type: "text", Text: "released"}}}, nil
		},
	}
}

func (tool *lifecycleTool) unblock() {
	tool.releaseOnce.Do(func() { close(tool.release) })
}

func newLifecycleTransport(t *testing.T, maxSessions int, tool *lifecycleTool, onRequest func(*http.Request)) (*retryFixture, *Transport) {
	t.Helper()
	fixture := newRetryFixture(t)
	transport, err := NewTransport(TransportConfig{
		Enabled: true, Credentials: fixture.credentials, Tools: []Tool{tool.definition()}, MaxSessions: maxSessions, MaxConcurrentRequests: 1,
		RequestInfo: func(r *http.Request) RequestInfo {
			if onRequest != nil {
				onRequest(r)
			}
			return RequestInfo{ClientIP: net.ParseIP("127.0.0.1"), Host: r.Host, Proto: "http"}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		tool.unblock()
		ctx, cancel := context.WithTimeout(context.Background(), lifecycleWait)
		defer cancel()
		if err := transport.Shutdown(ctx); err != nil {
			t.Errorf("cleanup transport shutdown: %v", err)
		}
	})
	return fixture, transport
}

func lifecycleRequest(ctx context.Context, t *testing.T, transport *Transport, credential, method, body, sessionID string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, "http://127.0.0.1/mcp", strings.NewReader(body))
	if ctx != nil {
		request = request.WithContext(ctx)
	}
	request.Host = "127.0.0.1"
	request.RemoteAddr = "127.0.0.1:12345"
	request.Header.Set("Authorization", "Bearer "+credential)
	request.Header.Set("Accept", "application/json, text/event-stream")
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if sessionID != "" {
		request.Header.Set("Mcp-Session-Id", sessionID)
		request.Header.Set("MCP-Protocol-Version", ProtocolVersion)
	}
	response := httptest.NewRecorder()
	transport.ServeHTTP(response, request)
	return response
}

func initializeLifecycleSession(t *testing.T, transport *Transport, secret string) string {
	t.Helper()
	response := lifecycleRequest(t.Context(), t, transport, secret, http.MethodPost,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"lifecycle-test","version":"1"}}}`, "")
	if response.Code != http.StatusOK {
		t.Fatalf("initialize status=%d body=%s", response.Code, response.Body.String())
	}
	sessionID := response.Header().Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatal("initialize response did not include an MCP session ID")
	}
	response = lifecycleRequest(t.Context(), t, transport, secret, http.MethodPost,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`, sessionID)
	if response.Code < http.StatusOK || response.Code >= http.StatusMultipleChoices {
		t.Fatalf("initialized notification status=%d body=%s", response.Code, response.Body.String())
	}
	return sessionID
}

func callLifecycleTool(t *testing.T, transport *Transport, secret, sessionID string) *httptest.ResponseRecorder {
	t.Helper()
	return lifecycleRequest(t.Context(), t, transport, secret, http.MethodPost,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"hold","arguments":{}}}`, sessionID)
}

func waitLifecycle(t *testing.T, signal <-chan struct{}, name string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(lifecycleWait):
		t.Fatalf("timed out waiting for %s", name)
	}
}

func TestTransportPreservesNumericIDs(t *testing.T) {
	tool := newLifecycleTool(false)
	fixture, transport := newLifecycleTransport(t, 1, tool, nil)
	transport.config.MaxConcurrentRequests = 2
	sessionID := initializeLifecycleSession(t, transport, fixture.secret)
	post := func(body string) *httptest.ResponseRecorder {
		return lifecycleRequest(t.Context(), t, transport, fixture.secret, http.MethodPost, body, sessionID)
	}
	check := func(response *httptest.ResponseRecorder, status int, id string) {
		t.Helper()
		var reply map[string]jsontext.Value
		if response.Code != status || response.Header().Get("Content-Type") != "application/json" ||
			json.Unmarshal(response.Body.Bytes(), &reply) != nil || string(reply["id"]) != id {
			t.Fatalf("want status %d with ID %s, got %d: %s", status, id, response.Code, response.Body)
		}
	}

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- post(`{"jsonrpc":"2.0","id":9007199254740993,"method":"tools/call","params":{"name":"hold","arguments":{}}}`)
	}()
	waitLifecycle(t, tool.entered, "tool entry")
	duplicate := post(`{"jsonrpc":"2.0","id":9007199254740993.0e+0,"method":"ping"}`)
	check(duplicate, http.StatusBadRequest, "9007199254740993.0e+0")
	tool.unblock()
	select {
	case response := <-done:
		check(response, http.StatusOK, "9007199254740993")
	case <-time.After(lifecycleWait):
		t.Fatal("timed out waiting for numeric request")
	}
}

func TestTransportShutdownCancelsAndWaitsForToolExit(t *testing.T) {
	tool := newLifecycleTool(true)
	fixture, transport := newLifecycleTransport(t, 1, tool, nil)
	sessionID := initializeLifecycleSession(t, transport, fixture.secret)
	callDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { callDone <- callLifecycleTool(t, transport, fixture.secret, sessionID) }()
	waitLifecycle(t, tool.entered, "tool entry")

	shutdownDone := make(chan error, 1)
	go func() { shutdownDone <- transport.Shutdown(t.Context()) }()
	waitLifecycle(t, tool.canceled, "tool cancellation")
	response := lifecycleRequest(t.Context(), t, transport, fixture.secret, http.MethodPost,
		`{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"new-client","version":"1"}}}`, "")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("new request during shutdown status=%d body=%s, want 503", response.Code, response.Body.String())
	}
	select {
	case response := <-callDone:
		t.Fatalf("tool dispatch exited before release: status=%d body=%s", response.Code, response.Body.String())
	default:
	}
	select {
	case err := <-shutdownDone:
		t.Fatalf("Shutdown returned before tool exit: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	tool.unblock()
	select {
	case response := <-callDone:
		if response.Code != http.StatusOK {
			t.Fatalf("tool call status=%d body=%s", response.Code, response.Body.String())
		}
	case <-time.After(lifecycleWait):
		t.Fatal("tool request did not finish after release")
	}
	select {
	case err := <-shutdownDone:
		if err != nil {
			t.Fatalf("Shutdown after tool exit: %v", err)
		}
	case <-time.After(lifecycleWait):
		t.Fatal("Shutdown did not finish after tool exit")
	}
	response = lifecycleRequest(t.Context(), t, transport, fixture.secret, http.MethodPost,
		`{"jsonrpc":"2.0","id":4,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"late-client","version":"1"}}}`, "")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("request after permanent shutdown status=%d body=%s, want 503", response.Code, response.Body.String())
	}
}

func TestTransportShutdownDeadlineRetainsAdmissionSealUntilDrain(t *testing.T) {
	tool := newLifecycleTool(false)
	fixture, transport := newLifecycleTransport(t, 1, tool, nil)
	sessionID := initializeLifecycleSession(t, transport, fixture.secret)
	callDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { callDone <- callLifecycleTool(t, transport, fixture.secret, sessionID) }()
	waitLifecycle(t, tool.entered, "context-ignoring tool entry")

	shutdownContext, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	err := transport.Shutdown(shutdownContext)
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("bounded Shutdown error=%v, want deadline exceeded", err)
	}
	select {
	case <-tool.canceled:
	case <-time.After(lifecycleWait):
		t.Fatal("Shutdown deadline did not cancel the tool")
	}
	response := lifecycleRequest(t.Context(), t, transport, fixture.secret, http.MethodPost,
		`{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"during-timeout","version":"1"}}}`, "")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("new request after timed-out Shutdown status=%d body=%s, want 503", response.Code, response.Body.String())
	}
	repeatedShutdownContext, cancelRepeatedShutdown := context.WithTimeout(t.Context(), 100*time.Millisecond)
	err = transport.Shutdown(repeatedShutdownContext)
	cancelRepeatedShutdown()
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("repeated bounded Shutdown error=%v, want deadline exceeded while tool is blocked", err)
	}
	select {
	case response := <-callDone:
		t.Fatalf("context-ignoring tool exited before release: status=%d body=%s", response.Code, response.Body.String())
	default:
	}

	tool.unblock()
	select {
	case response := <-callDone:
		if response.Code != http.StatusOK {
			t.Fatalf("tool call after release status=%d body=%s", response.Code, response.Body.String())
		}
	case <-time.After(lifecycleWait):
		t.Fatal("context-ignoring tool request did not finish after release")
	}
	drainContext, cancelDrain := context.WithTimeout(t.Context(), lifecycleWait)
	defer cancelDrain()
	if err := transport.Shutdown(drainContext); err != nil {
		t.Fatalf("later Shutdown did not drain released tool: %v", err)
	}
	response = lifecycleRequest(t.Context(), t, transport, fixture.secret, http.MethodPost,
		`{"jsonrpc":"2.0","id":4,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"after-drain","version":"1"}}}`, "")
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("request after completed Shutdown status=%d body=%s, want 503", response.Code, response.Body.String())
	}
}

func TestTransportDeleteDrainsThenRetryRestoresSessionCapacity(t *testing.T) {
	deleteStarted := make(chan struct{}, 2)
	tool := newLifecycleTool(false)
	fixture, transport := newLifecycleTransport(t, 1, tool, func(r *http.Request) {
		if r.Method == http.MethodDelete {
			select {
			case deleteStarted <- struct{}{}:
			default:
			}
		}
	})
	sessionID := initializeLifecycleSession(t, transport, fixture.secret)
	callDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { callDone <- callLifecycleTool(t, transport, fixture.secret, sessionID) }()
	waitLifecycle(t, tool.entered, "tool entry before DELETE")

	deleteContext, cancel := context.WithCancel(t.Context())
	defer cancel()
	firstDelete := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		firstDelete <- lifecycleRequest(deleteContext, t, transport, fixture.secret, http.MethodDelete, "", sessionID)
	}()
	waitLifecycle(t, deleteStarted, "first DELETE entering transport")
	waitLifecycle(t, tool.canceled, "DELETE cancellation")
	cancel()
	var response *httptest.ResponseRecorder
	select {
	case response = <-firstDelete:
	case <-time.After(lifecycleWait):
		cancel()
		t.Fatal("bounded DELETE did not return")
	}
	cancel()
	if response.Code != http.StatusServiceUnavailable || !strings.Contains(response.Body.String(), "MCP session is still draining") {
		t.Fatalf("first DELETE status=%d body=%q, want draining HTTP 503", response.Code, response.Body.String())
	}
	response = lifecycleRequest(t.Context(), t, transport, fixture.secret, http.MethodPost,
		`{"jsonrpc":"2.0","id":3,"method":"tools/list","params":{}}`, sessionID)
	if response.Code != http.StatusTooManyRequests {
		t.Fatalf("request while cancelled tool still runs status=%d body=%s, want 429", response.Code, response.Body.String())
	}

	retryDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		retryDone <- lifecycleRequest(t.Context(), t, transport, fixture.secret, http.MethodDelete, "", sessionID)
	}()
	waitLifecycle(t, deleteStarted, "retry DELETE entering transport")
	select {
	case response := <-retryDone:
		t.Fatalf("retry DELETE returned before tool exit: status=%d body=%s", response.Code, response.Body.String())
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case response := <-callDone:
		t.Fatalf("tool dispatch exited before explicit release: status=%d body=%s", response.Code, response.Body.String())
	default:
	}

	tool.unblock()
	select {
	case response := <-callDone:
		if response.Code != http.StatusOK {
			t.Fatalf("tool call status=%d body=%s", response.Code, response.Body.String())
		}
	case <-time.After(lifecycleWait):
		t.Fatal("tool request did not finish after release")
	}
	select {
	case response := <-retryDone:
		if response.Code < http.StatusOK || response.Code >= http.StatusMultipleChoices {
			t.Fatalf("retry DELETE status=%d body=%s", response.Code, response.Body.String())
		}
	case <-time.After(lifecycleWait):
		t.Fatal("retry DELETE did not finish after tool exit")
	}
	newSessionID := initializeLifecycleSession(t, transport, fixture.secret)
	if newSessionID == sessionID {
		t.Fatal("session capacity recovery reused the deleted session ID")
	}
}
