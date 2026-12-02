package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/websocket"
)

func TestHAClientReconnectsAfterDroppedSocket(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.WriteJSON(map[string]any{"type": "auth_required"})
		var msg map[string]any
		_ = conn.ReadJSON(&msg)
		_ = conn.WriteJSON(map[string]any{"type": "auth_ok"})
		for conn.ReadJSON(&msg) == nil {
			_ = conn.WriteJSON(map[string]any{"id": msg["id"], "success": true, "result": []any{}})
		}
	}))
	defer server.Close()
	client, err := ConnectHA(context.Background(), server.URL, "token")
	if err != nil {
		t.Fatal(err)
	}
	_ = client.conn.Close() // simulate HA restart / dropped connection
	if _, err := client.States(context.Background(), nil); err != nil {
		t.Fatalf("no reconnect: %v", err)
	}
}
