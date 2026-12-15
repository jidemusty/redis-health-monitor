package main

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

func parseRedisAddrs(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, errors.New("no addresses given")
	}

	parts := strings.Split(raw, ",")
	addrs := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))

	for i, part := range parts {
		entry := strings.TrimSpace(part)
		if entry == "" {
			return nil, fmt.Errorf("entry %d is empty", i+1)
		}

		addr, err := normalizeAddr(entry)
		if err != nil {
			return nil, fmt.Errorf("invalid address %q: %w", entry, err)
		}

		if seen[addr] {
			return nil, fmt.Errorf("duplicate address %q", addr)
		}

		seen[addr] = true
		addrs = append(addrs, addr)
	}

	return addrs, nil
}

func normalizeAddr(entry string) (string, error) {
	host, portStr, err := net.SplitHostPort(entry)
	if err != nil {
		var addrErr *net.AddrError
		if errors.As(err, &addrErr) {
			return "", errors.New(addrErr.Err) // drop the repeated address from the message
		}

		return "", err
	}

	if host == "" {
		return "", errors.New("missing host")
	}

	port, err := strconv.ParseUint(portStr, 10, 16)
	if err != nil || port == 0 {
		return "", errors.New("port must be a number from 1 to 65535")
	}

	return net.JoinHostPort(host, strconv.FormatUint(port, 10)), nil
}
