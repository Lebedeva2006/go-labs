package postgres

import "testing"

const (
	opInsert  = "INSERT"
	collTrips = "trips"
)

func TestParseSQL(t *testing.T) {
	tests := []struct {
		name     string
		sql      string
		wantOp   string
		wantColl string
	}{
		{"insert", `INSERT INTO trips (id, user_id) VALUES ($1, $2)`, opInsert, collTrips},
		{"insert history", `INSERT INTO trip_status_history (trip_id) VALUES ($1)`, opInsert, "trip_status_history"},
		{"insert lowercase", `insert into trips (id) values ($1)`, opInsert, collTrips},
		{"select", `SELECT id, price FROM trips WHERE id = $1`, "SELECT", collTrips},
		{"update", `UPDATE trips SET status = $1 WHERE id = $2`, "UPDATE", collTrips},
		{"begin", `BEGIN`, "BEGIN", ""},
		{"commit", `COMMIT`, "COMMIT", ""},
		{"empty", ``, "unknown", ""},
		{"leading spaces", "  \n INSERT INTO trips (id) VALUES ($1)", opInsert, collTrips},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			op, coll := parseSQL(tt.sql)

			if op != tt.wantOp {
				t.Errorf("op = %q, want %q", op, tt.wantOp)
			}
			if coll != tt.wantColl {
				t.Errorf("collection = %q, want %q", coll, tt.wantColl)
			}
		})
	}
}
