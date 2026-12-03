package service

type Health struct {
	Status   string   `json:"status"`
	DB       string   `json:"db"`
	Schema   string   `json:"schema"`
	Reasons  []string `json:"reasons"`
	Guidance string   `json:"guidance,omitempty"`
}

type MigrationState struct {
	Version int64
	Applied bool
	Dirty   bool
}

func DatabaseDown() Health {
	return Health{"degraded", "down", "pending", []string{"db_unavailable"}, "Check the MySQL connection."}
}

func SchemaUnavailable() Health {
	return Health{"degraded", "up", "pending", []string{"schema_unavailable"}, "Check access to the migration metadata."}
}

func ClassifySchema(state MigrationState, expected int64) Health {
	reason, guidance := "", ""
	switch {
	case state.Dirty:
		reason, guidance = "schema_dirty", "Inspect the failed migration before repair or index rebuild."
	case !state.Applied:
		reason, guidance = "schema_unapplied", "Run devknowledge migrate up explicitly."
	case state.Version < expected:
		reason, guidance = "schema_behind", "Run devknowledge migrate up explicitly."
	case state.Version > expected:
		reason, guidance = "schema_ahead", "Use a binary that supports the applied schema."
	default:
		return Health{"ok", "up", "current", []string{}, ""}
	}
	return Health{"degraded", "up", "pending", []string{reason}, guidance}
}

type WriteRejection struct {
	Code string
}

func (e *WriteRejection) Error() string {
	return e.Code
}

// RequireWritable is the runtime guard for mutating service calls.
func (h Health) RequireWritable() error {
	if h.DB != "up" {
		return &WriteRejection{Code: "E_DB_UNAVAILABLE"}
	}
	if h.Schema != "current" || h.Status != "ok" {
		return &WriteRejection{Code: "E_SCHEMA_PENDING"}
	}
	return nil
}
