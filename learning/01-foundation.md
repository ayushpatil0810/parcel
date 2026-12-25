# Go project and configuration

The `go.mod` file gives TaskForge its module name and pins the minimum Go version. [internal/config/database.go](../internal/config/database.go) defines the shared `Database` settings.

1. `LoadDatabase` requires a nonblank `DATABASE_URL`.
2. It starts with a 16-connection limit and a 3-second query timeout.
3. It parses optional overrides and returns a validated struct. Invalid overrides return an error naming the variable without including its value.

```go
cfg, err := config.LoadDatabase(os.LookupEnv)
```

Passing the lookup function is a small form of dependency injection. Production commands can read the environment with `os.LookupEnv`. The tests supply a map lookup, so they can exercise defaults, overrides, and invalid settings without changing process-wide state. The connection string is required here. The database client handles its syntax and connectivity when a command connects.

Run `go test ./internal/config -run TestLoadDatabase` from the repository root to exercise the configuration boundary.
