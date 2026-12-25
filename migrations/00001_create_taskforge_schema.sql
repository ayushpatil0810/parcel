-- +goose Up
CREATE SCHEMA taskforge;

-- +goose Down
DROP SCHEMA taskforge;
