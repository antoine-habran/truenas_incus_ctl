package cmd

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
)

func TestSnapshotWriteFallback(t *testing.T) {
	missing := json.RawMessage(`{"error":{"code":-32601}}`)
	ok := json.RawMessage(`{"result":true}`)
	for _, operation := range []string{"create", "clone", "rollback", "delete"} {
		t.Run(operation, func(t *testing.T) {
			session := &snapshotQuerySession{replies: []json.RawMessage{missing, ok}}
			data, err := writeSnapshot(session, operation, 10, []interface{}{}, nil, 1, false)
			want := []string{"zfs.snapshot." + operation, "pool.snapshot." + operation}
			if err != nil || string(data) != string(ok) || !reflect.DeepEqual(session.methods, want) {
				t.Fatalf("methods = %v, response = %s, error = %v", session.methods, data, err)
			}
		})
	}

	t.Run("transport error does not retry the write", func(t *testing.T) {
		failure := errors.New("connection closed")
		session := &snapshotQuerySession{replies: []json.RawMessage{nil}, transport: failure}
		_, err := writeSnapshot(session, "create", 10, nil, nil, 1, false)
		if !errors.Is(err, failure) || len(session.methods) != 1 {
			t.Fatalf("methods = %v, error = %v", session.methods, err)
		}
	})
}
