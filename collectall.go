package main

import (
	"errors"
	"fmt"
)

func collectAll(addrs []string, collect func(addr string) error) error {
	var errs []error

	for _, addr := range addrs {
		if err := collect(addr); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", addr, err))
		}
	}

	return errors.Join(errs...)
}
