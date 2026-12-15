package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestCollectAll_ContinuesAfterFailure(t *testing.T) {
	addrs := []string{"127.0.0.1:6380", "127.0.0.1:6381", "127.0.0.1:6382"}
	errDown := errors.New("connection refused")

	var called []string
	err := collectAll(addrs, func(addr string) error {
		called = append(called, addr)
		if addr == "127.0.0.1:6381" {
			return errDown
		}
		return nil
	})

	// Every address was tried, in order, including the one after the failure.
	if !slices.Equal(called, addrs) {
		t.Errorf("called = %v, want %v", called, addrs)
	}

	if err == nil {
		t.Fatal("collectAll() = nil, want an error for the failed instance")
	}
	if !strings.Contains(err.Error(), "127.0.0.1:6381") {
		t.Errorf("error = %q, want it to name the failed address", err)
	}
	if strings.Contains(err.Error(), "127.0.0.1:6380") || strings.Contains(err.Error(), "127.0.0.1:6382") {
		t.Errorf("error = %q, should not mention the instances that succeeded", err)
	}
	if !errors.Is(err, errDown) {
		t.Errorf("errors.Is(err, errDown) = false, want the original error preserved")
	}
}

func TestCollectAll_AllSucceed(t *testing.T) {
	err := collectAll([]string{"a:1", "b:2"}, func(string) error { return nil })
	if err != nil {
		t.Errorf("collectAll() = %v, want nil", err)
	}
}

func TestCollectAll_ReportsEveryFailure(t *testing.T) {
	err := collectAll([]string{"a:1", "b:2", "c:3"}, func(addr string) error {
		if addr == "b:2" {
			return nil
		}
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("collectAll() = nil, want an error")
	}
	for _, addr := range []string{"a:1", "c:3"} {
		if !strings.Contains(err.Error(), addr) {
			t.Errorf("error = %q, want it to name %s", err, addr)
		}
	}
	if strings.Contains(err.Error(), "b:2") {
		t.Errorf("error = %q, should not name the instance that succeeded", err)
	}
}

func TestCollectAll_NoAddresses(t *testing.T) {
	if err := collectAll(nil, func(string) error { return errors.New("unexpected call") }); err != nil {
		t.Errorf("collectAll(nil) = %v, want nil", err)
	}
}
