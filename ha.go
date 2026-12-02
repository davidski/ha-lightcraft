package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

type LightState struct {
	EntityID  string         `json:"entity_id"`
	State     string         `json:"state"`
	Attribute map[string]any `json:"attributes"`
}

type StateAPI interface {
	States(context.Context, []string) (map[string]LightState, error)
	CallService(context.Context, string, string, string, map[string]any) error
}

type HAClient struct {
	conn       *websocket.Conn
	url, token string
	next       atomic.Int64
	mu         sync.Mutex
}

type LightLocation struct {
	Floor string
	Area  string
}

type HAEntityMetadata struct {
	EntityID       string `json:"entity_id"`
	Platform       string `json:"platform"`
	DeviceID       string `json:"device_id"`
	ConfigEntryID  string `json:"config_entry_id"`
	TranslationKey string `json:"translation_key"`
}

type HAInventory struct {
	Locations map[string]LightLocation
	Metadata  map[string]HAEntityMetadata
}

type HAInventoryStatus struct {
	Connected           bool
	StatesReady         bool
	EntityRegistryReady bool
	Error               string
}

// fetchInventory preserves states and locations when registry metadata cannot be loaded.
// A non-nil error is fatal only when status.StatesReady is false.
func fetchInventory(ctx context.Context, api StateAPI) (map[string]LightState, HAInventory, HAInventoryStatus, error) {
	status := HAInventoryStatus{Connected: true}
	states, err := api.States(ctx, nil)
	if err != nil {
		status.Error = err.Error()
		return nil, HAInventory{}, status, err
	}
	status.StatesReady = true
	inventory := HAInventory{Locations: map[string]LightLocation{}, Metadata: map[string]HAEntityMetadata{}}
	if client, ok := api.(interface {
		Inventory(context.Context) (HAInventory, error)
	}); ok {
		inventory, err = client.Inventory(ctx)
		if err == nil {
			status.EntityRegistryReady = true
		} else {
			status.Error = err.Error()
			inventory.Metadata = nil
		}
	} else if client, ok := api.(interface {
		LightLocations(context.Context) (map[string]LightLocation, error)
	}); ok {
		inventory.Locations, err = client.LightLocations(ctx)
		if err != nil {
			status.Error = err.Error()
		} else {
			status.Error = "entity registry metadata is unavailable"
		}
	} else {
		status.Error = "entity registry metadata is unavailable"
	}
	return states, inventory, status, err
}

func (c *HAClient) Inventory(ctx context.Context) (HAInventory, error) {
	entities, err := c.Call(ctx, "config/entity_registry/list", nil)
	if err != nil {
		return HAInventory{}, err
	}
	areas, err := c.Call(ctx, "config/area_registry/list", nil)
	if err != nil {
		return HAInventory{}, err
	}
	floors, err := c.Call(ctx, "config/floor_registry/list", nil)
	if err != nil {
		return HAInventory{}, err
	}
	devices, err := c.Call(ctx, "config/device_registry/list", nil)
	if err != nil {
		return HAInventory{}, err
	}
	areaNames := map[string]string{}
	areaFloors := map[string]string{}
	for _, raw := range resultItems(areas) {
		var value struct {
			AreaID  string `json:"area_id"`
			Name    string `json:"name"`
			FloorID string `json:"floor_id"`
		}
		if json.Unmarshal(raw, &value) == nil {
			areaNames[value.AreaID] = value.Name
			areaFloors[value.AreaID] = value.FloorID
		}
	}
	floorNames := map[string]string{}
	for _, raw := range resultItems(floors) {
		var value struct {
			FloorID string `json:"floor_id"`
			Name    string `json:"name"`
		}
		if json.Unmarshal(raw, &value) == nil {
			floorNames[value.FloorID] = value.Name
		}
	}
	deviceAreas := map[string]string{}
	for _, raw := range resultItems(devices) {
		var value struct {
			ID     string `json:"id"`
			AreaID string `json:"area_id"`
		}
		if json.Unmarshal(raw, &value) == nil {
			deviceAreas[value.ID] = value.AreaID
		}
	}
	locations := map[string]LightLocation{}
	metadata, entityAreas := parseEntityRegistry(entities)
	for entityID, areaID := range entityAreas {
		if strings.HasPrefix(entityID, "light.") {
			if areaID == "" {
				areaID = deviceAreas[metadata[entityID].DeviceID]
			}
			locations[entityID] = LightLocation{Area: areaNames[areaID], Floor: floorNames[areaFloors[areaID]]}
		}
	}
	return HAInventory{Locations: locations, Metadata: metadata}, nil
}

func (c *HAClient) LightLocations(ctx context.Context) (map[string]LightLocation, error) {
	inventory, err := c.Inventory(ctx)
	if err != nil {
		return nil, err
	}
	return inventory.Locations, nil
}

func resultItems(response map[string]any) [][]byte {
	values, _ := response["result"].([]any)
	items := make([][]byte, 0, len(values))
	for _, value := range values {
		if encoded, err := json.Marshal(value); err == nil {
			items = append(items, encoded)
		}
	}
	return items
}

func parseEntityRegistry(response map[string]any) (map[string]HAEntityMetadata, map[string]string) {
	metadata := map[string]HAEntityMetadata{}
	areas := map[string]string{}
	for _, raw := range resultItems(response) {
		var value struct {
			HAEntityMetadata
			AreaID string `json:"area_id"`
		}
		if json.Unmarshal(raw, &value) == nil && value.EntityID != "" {
			metadata[value.EntityID] = value.HAEntityMetadata
			areas[value.EntityID] = value.AreaID
		}
	}
	return metadata, areas
}

func (c *HAClient) States(ctx context.Context, entities []string) (map[string]LightState, error) {
	response, err := c.Call(ctx, "get_states", nil)
	if err != nil {
		return nil, err
	}
	data, ok := response["result"].([]any)
	if !ok {
		return nil, fmt.Errorf("HA get_states returned unexpected result")
	}
	wanted := map[string]bool{}
	for _, entity := range entities {
		wanted[entity] = true
	}
	result := map[string]LightState{}
	for _, item := range data {
		encoded, err := json.Marshal(item)
		if err != nil {
			return nil, err
		}
		var state LightState
		if err := json.Unmarshal(encoded, &state); err != nil {
			return nil, err
		}
		if len(entities) == 0 || wanted[state.EntityID] {
			result[state.EntityID] = state
		}
	}
	return result, nil
}

func (c *HAClient) CallService(ctx context.Context, domain, service, entityID string, data map[string]any) error {
	serviceData := map[string]any{}
	for key, value := range data {
		serviceData[key] = value
	}
	_, err := c.Call(ctx, "call_service", map[string]any{
		"domain":       domain,
		"service":      service,
		"target":       map[string]any{"entity_id": entityID},
		"service_data": serviceData,
	})
	return err
}

func ConnectHA(ctx context.Context, baseURL, token string) (*HAClient, error) {
	wsURL := strings.TrimRight(baseURL, "/")
	wsURL = strings.Replace(wsURL, "https://", "wss://", 1)
	wsURL = strings.Replace(wsURL, "http://", "ws://", 1) + "/api/websocket"
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, http.Header{})
	if err != nil {
		return nil, fmt.Errorf("connect HA: %w", err)
	}
	client := &HAClient{conn: conn, url: baseURL, token: token}
	var hello struct {
		Type string `json:"type"`
	}
	if err := conn.ReadJSON(&hello); err != nil || hello.Type != "auth_required" {
		_ = conn.Close()
		return nil, fmt.Errorf("HA websocket auth handshake failed")
	}
	if err := conn.WriteJSON(map[string]any{"type": "auth", "access_token": token}); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("authenticate HA: %w", err)
	}
	var auth struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	}
	if err := conn.ReadJSON(&auth); err != nil || auth.Type != "auth_ok" {
		_ = conn.Close()
		if auth.Message == "" {
			auth.Message = "authentication rejected"
		}
		return nil, fmt.Errorf("authenticate HA: %s", auth.Message)
	}
	return client, nil
}

func (c *HAClient) Close() error { return c.conn.Close() }

// Call redials once when the socket has died (HA restart, idle drop) so a long-running editor recovers.
func (c *HAClient) Call(ctx context.Context, command string, payload map[string]any) (map[string]any, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	response, err := c.call(ctx, command, payload)
	var failed *haCommandError
	if err == nil || errors.As(err, &failed) || c.url == "" {
		return response, err
	}
	fresh, dialErr := ConnectHA(ctx, c.url, c.token)
	if dialErr != nil {
		return nil, fmt.Errorf("%w (reconnect: %v)", err, dialErr)
	}
	_ = c.conn.Close()
	c.conn = fresh.conn
	return c.call(ctx, command, payload)
}

type haCommandError struct{ msg string }

func (e *haCommandError) Error() string { return e.msg }

func (c *HAClient) call(ctx context.Context, command string, payload map[string]any) (map[string]any, error) {
	id := c.next.Add(1)
	message := map[string]any{"id": id, "type": command}
	for key, value := range payload {
		message[key] = value
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetWriteDeadline(deadline)
		_ = c.conn.SetReadDeadline(deadline)
	} else {
		_ = c.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
		_ = c.conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	}
	if err := c.conn.WriteJSON(message); err != nil {
		return nil, fmt.Errorf("HA command %s: %w", command, err)
	}
	for {
		var response map[string]any
		if err := c.conn.ReadJSON(&response); err != nil {
			return nil, fmt.Errorf("read HA command %s: %w", command, err)
		}
		responseID, ok := response["id"].(float64)
		if !ok || int64(responseID) != id {
			continue
		}
		if success, ok := response["success"].(bool); !ok || !success {
			message, _ := response["error"].(map[string]any)
			return nil, &haCommandError{fmt.Sprintf("HA command %s failed: %s", command, errorMessage(message))}
		}
		return response, nil
	}
}

func errorMessage(value map[string]any) string {
	if value == nil {
		return "unknown error"
	}
	data, _ := json.Marshal(value)
	return string(data)
}
