package main

import (
	"fmt"
	"net/url"
	"time"
)

func parseHistoryQuery(q url.Values) (instance, metric string, from, to time.Time, err error) {
	instance = q.Get("instance")

	if instance == "" {
		return "", "", time.Time{}, time.Time{}, fmt.Errorf(`missing "instance"`)
	}

	metric = q.Get("metric")
	if !q.Has("metric") {
		metric = usedMemoryMetric
	} else if metric == "" {
		return "", "", time.Time{}, time.Time{}, fmt.Errorf(`empty "metric"`)
	}

	from, err = parseTimeParam(q, "from")
	if err != nil {
		return "", "", time.Time{}, time.Time{}, err
	}

	to, err = parseTimeParam(q, "to")
	if err != nil {
		return "", "", time.Time{}, time.Time{}, err
	}

	if !from.Before(to) {
		return "", "", time.Time{}, time.Time{}, fmt.Errorf(`"from" (%s) must be before "to" (%s)`,
			from.Format(time.RFC3339), to.Format(time.RFC3339))
	}

	return instance, metric, from, to, nil
}

func parseTimeParam(q url.Values, name string) (time.Time, error) {
	value := q.Get(name)

	if value == "" {
		return time.Time{}, fmt.Errorf("missing %q", name)
	}

	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid %q: %w", name, err)
	}

	return t.UTC(), nil
}
