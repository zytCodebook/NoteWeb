package service

import (
	"errors"
	"testing"
)

func TestSchemaVersion(t *testing.T) {
	tests := []struct {
		name, status, schema, reason, guidance string
		value                                  MigrationState
	}{
		{"Unapplied", "degraded", "pending", "schema_unapplied", "Run devknowledge migrate up explicitly.", MigrationState{}},
		{"Behind", "degraded", "pending", "schema_behind", "Run devknowledge migrate up explicitly.", MigrationState{Version: 1, Applied: true}},
		{"Dirty", "degraded", "pending", "schema_dirty", "Inspect the failed migration before repair or index rebuild.", MigrationState{Version: 2, Applied: true, Dirty: true}},
		{"Ahead", "degraded", "pending", "schema_ahead", "Use a binary that supports the applied schema.", MigrationState{Version: 3, Applied: true}},
		{"Current", "ok", "current", "", "", MigrationState{Version: 2, Applied: true}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			h := ClassifySchema(test.value, 2)
			if h.Status != test.status || h.DB != "up" || h.Schema != test.schema || h.Guidance != test.guidance {
				t.Errorf("unexpected health: %+v", h)
			}
			if test.reason == "" {
				if len(h.Reasons) != 0 || h.RequireWritable() != nil {
					t.Fatal("current schema has a degraded reason")
				}
			} else if len(h.Reasons) != 1 || h.Reasons[0] != test.reason || h.RequireWritable() == nil {
				t.Fatal("degraded state must report its distinct reason and reject writes")
			}
		})
	}
}

func TestWriteRejectedWhenDBDown(t *testing.T) {
	var rejection *WriteRejection
	if err := DatabaseDown().RequireWritable(); !errors.As(err, &rejection) || rejection.Code != "E_DB_UNAVAILABLE" {
		t.Fatal("DB down did not reject the write before filesystem access")
	}
}
