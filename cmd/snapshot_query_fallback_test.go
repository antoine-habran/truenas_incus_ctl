package cmd

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

type snapshotQuerySession struct {
	UnitTestSession
	methods   []string
	replies   []json.RawMessage
	transport error
	params    []interface{}
}

func (s *snapshotQuerySession) CallRaw(method string, _ int64, params interface{}) (json.RawMessage, error) {
	s.methods = append(s.methods, method)
	s.params = append(s.params, params)
	if len(s.methods) > len(s.replies) {
		return nil, errors.New("unexpected query")
	}
	return s.replies[len(s.methods)-1], s.transport
}

func TestSnapshotQueryFallback(t *testing.T) {
	const oldMethod = "zfs.snapshot.query"
	const newMethod = "pool.snapshot.query"

	tests := []struct {
		name        string
		category    string
		replies     []json.RawMessage
		transport   error
		wantMethods []string
		wantError   bool
		properties  []string
		wantClones  string
	}{
		{
			name: "legacy endpoint works", category: "zfs.snapshot",
			replies:     []json.RawMessage{json.RawMessage(`{"result":[]}`)},
			wantMethods: []string{oldMethod},
		},
		{
			name: "missing snapshot method and two clones", category: "zfs.snapshot",
			replies: []json.RawMessage{
				json.RawMessage(`{"error":{"code":-32601,"message":"Method does not exist"}}`),
				json.RawMessage(`{"result":[{"id":"tank/data/child@snap","createtxg":"42"}]}`),
				json.RawMessage(`{"result":[{"id":"tank/clone-b"},{"id":"tank/clone-a"}]}`),
			},
			wantMethods: []string{oldMethod, newMethod, "pool.dataset.query"},
			properties:  []string{"clones"}, wantClones: "tank/clone-a,tank/clone-b",
		},
		{
			name: "no clones", category: "zfs.snapshot",
			replies: []json.RawMessage{
				json.RawMessage(`{"error":{"code":-32601}}`),
				json.RawMessage(`{"result":[{"id":"tank/data/child@snap"}]}`),
				json.RawMessage(`{"result":[]}`),
			},
			wantMethods: []string{oldMethod, newMethod, "pool.dataset.query"},
			properties:  []string{"clones"}, wantClones: "-",
		},
		{
			name: "clone lookup error", category: "zfs.snapshot",
			replies: []json.RawMessage{
				json.RawMessage(`{"error":{"code":-32601}}`),
				json.RawMessage(`{"result":[{"id":"tank/data/child@snap"}]}`),
				json.RawMessage(`{"error":{"code":-32000}}`),
			},
			wantMethods: []string{oldMethod, newMethod, "pool.dataset.query"},
			properties:  []string{"clones"}, wantError: true,
		},
		{
			name: "invalid clone lookup response", category: "zfs.snapshot",
			replies: []json.RawMessage{
				json.RawMessage(`{"error":{"code":-32601}}`),
				json.RawMessage(`{"result":[{"id":"tank/data/child@snap"}]}`),
				json.RawMessage(`{"result":[{}]}`),
			},
			wantMethods: []string{oldMethod, newMethod, "pool.dataset.query"},
			properties:  []string{"clones"}, wantError: true,
		},
		{
			name: "capacity query skips clone lookup", category: "zfs.snapshot",
			replies: []json.RawMessage{
				json.RawMessage(`{"error":{"code":-32601}}`),
				json.RawMessage(`{"result":[{"id":"tank/data/child@snap"}]}`),
			},
			wantMethods: []string{oldMethod, newMethod},
			properties:  []string{"used", "available"},
		},
		{
			name: "fallback error is preserved", category: "zfs.snapshot",
			replies: []json.RawMessage{
				json.RawMessage(`{"error":{"code":-32601}}`),
				json.RawMessage(`{"error":{"code":-32602}}`),
			},
			wantMethods: []string{oldMethod, newMethod}, wantError: true,
		},
		{
			name: "other snapshot RPC error", category: "zfs.snapshot",
			replies:     []json.RawMessage{json.RawMessage(`{"error":{"code":-32602}}`)},
			wantMethods: []string{oldMethod}, wantError: true,
		},
		{
			name: "transport error", category: "zfs.snapshot",
			replies:     []json.RawMessage{nil},
			transport:   errors.New("connection closed"),
			wantMethods: []string{oldMethod}, wantError: true,
		},
		{
			name: "unrelated missing method", category: "pool.dataset",
			replies:     []json.RawMessage{json.RawMessage(`{"error":{"code":-32601}}`)},
			wantMethods: []string{"pool.dataset.query"}, wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := &snapshotQuerySession{replies: tt.replies, transport: tt.transport}
			response, err := QueryApi(session, tt.category, []string{"tank/data"}, []string{"dataset"},
				tt.properties, typeQueryParams{shouldRecurse: true, valueOrder: []string{"value"}})
			if (err != nil) != tt.wantError {
				t.Fatalf("QueryApi error = %v, want error %v", err, tt.wantError)
			}
			if !reflect.DeepEqual(session.methods, tt.wantMethods) {
				t.Fatalf("methods = %v, want %v", session.methods, tt.wantMethods)
			}
			if tt.wantClones != "" {
				const want = `[[["OR",[["dataset","=","tank/data"],["dataset","^","tank/data/"]]]],{"extra":{"properties":["clones","createtxg"]}}]`
				got, err := json.Marshal(session.params[1])
				if err != nil || string(got) != want {
					t.Fatalf("fallback params = %s, error = %v, want %s", got, err, want)
				}
				const cloneParams = `[[["origin.parsed","=","tank/data/child@snap"]],{"select":["id"]}]`
				got, err = json.Marshal(session.params[2])
				if err != nil || string(got) != cloneParams {
					t.Fatalf("clone lookup params = %s, error = %v, want %s", got, err, cloneParams)
				}
				if got := response.resultsMap["tank/data/child@snap"]["clones"]; got != tt.wantClones {
					t.Fatalf("clones = %v, want %s", got, tt.wantClones)
				}
			}
		})
	}
}
