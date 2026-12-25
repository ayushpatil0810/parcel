package config

import (
	"errors"
	"net"
	"strconv"
)

// OpsAddress validates the private listener address for a process.
func OpsAddress(lookup func(string) (string, bool), fallback string) (string, error) {
	addr, ok := lookup("METRICS_ADDR")
	if !ok {
		addr = fallback
	}
	_, port, err := net.SplitHostPort(addr)
	_, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || portErr != nil {
		return "", errors.New("METRICS_ADDR must be a host and numeric port")
	}
	return addr, nil
}
