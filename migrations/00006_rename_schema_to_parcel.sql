-- +goose Up
ALTER SCHEMA taskforge RENAME TO parcel;

-- +goose Down
ALTER SCHEMA parcel RENAME TO taskforge;
