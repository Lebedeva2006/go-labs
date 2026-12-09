-- +goose Up
-- +goose StatementBegin
CREATE INDEX trips_active_last_activity_idx
    ON trips ((COALESCE(last_position_at, started_at)))
    WHERE status = 'active';
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX trips_active_last_activity_idx;
-- +goose StatementEnd
