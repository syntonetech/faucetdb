package handler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/faucetdb/faucet/internal/model"
)

func parsePoolConfig(raw json.RawMessage, current model.PoolConfig) (model.PoolConfig, error) {
	fields, err := rawObject(raw, "pool")
	if err != nil {
		return current, err
	}
	if fields == nil {
		return current, nil
	}
	setInt := func(name string, dst *int) error {
		if v, ok := fields[name]; ok {
			n, err := integerField(v, "pool."+name)
			if err != nil || n > math.MaxInt || n < math.MinInt {
				return fmt.Errorf("pool.%s must be an integer", name)
			}
			*dst = int(n)
		}
		return nil
	}
	if err := setInt("max_open_conns", &current.MaxOpenConns); err != nil {
		return current, err
	}
	if err := setInt("max_idle_conns", &current.MaxIdleConns); err != nil {
		return current, err
	}
	for _, item := range []struct {
		seconds, legacy string
		dst             *time.Duration
	}{
		{"conn_max_lifetime_seconds", "conn_max_lifetime", &current.ConnMaxLifetime},
		{"conn_max_idle_time_seconds", "conn_max_idle_time", &current.ConnMaxIdleTime},
	} {
		if _, exists := fields[item.seconds]; exists {
			if _, duplicate := fields[item.legacy]; duplicate {
				return current, fmt.Errorf("pool.%s conflicts with legacy field", item.seconds)
			}
			seconds, err := integerField(fields[item.seconds], "pool."+item.seconds)
			if err != nil || seconds < 0 || seconds > int64(model.MaxPoolDuration/time.Second) {
				return current, fmt.Errorf("pool.%s is out of range", item.seconds)
			}
			*item.dst = time.Duration(seconds) * time.Second
		} else if v, exists := fields[item.legacy]; exists {
			nanos, err := integerField(v, "pool."+item.legacy)
			if err != nil || nanos < 0 || nanos > int64(model.MaxPoolDuration) {
				return current, fmt.Errorf("pool.%s is out of range", item.legacy)
			}
			*item.dst = time.Duration(nanos)
		}
	}
	return current, nil
}

func parseTimeoutConfig(raw json.RawMessage, current model.TimeoutConfig) (model.TimeoutConfig, error) {
	fields, err := rawObject(raw, "timeouts")
	if err != nil {
		return current, err
	}
	if fields == nil {
		return current, nil
	}
	for _, item := range []struct {
		seconds, legacy string
		dst             *time.Duration
	}{
		{"connect_timeout_seconds", "connect_timeout", &current.ConnectTimeout},
		{"default_query_timeout_seconds", "default_query_timeout", &current.DefaultQueryTimeout},
		{"max_query_timeout_seconds", "max_query_timeout", &current.MaxQueryTimeout},
	} {
		if _, exists := fields[item.seconds]; exists {
			if _, duplicate := fields[item.legacy]; duplicate {
				return current, fmt.Errorf("timeouts.%s conflicts with legacy field", item.seconds)
			}
			seconds, err := integerField(fields[item.seconds], "timeouts."+item.seconds)
			if err != nil || seconds < 0 || seconds > int64(model.MaxQueryTimeout/time.Second) {
				return current, fmt.Errorf("timeouts.%s is out of range", item.seconds)
			}
			*item.dst = time.Duration(seconds) * time.Second
		} else if v, exists := fields[item.legacy]; exists {
			nanos, err := integerField(v, "timeouts."+item.legacy)
			if err != nil || nanos < 0 || nanos > int64(model.MaxQueryTimeout) {
				return current, fmt.Errorf("timeouts.%s is out of range", item.legacy)
			}
			*item.dst = time.Duration(nanos)
		}
	}
	return current, nil
}

func rawObject(raw json.RawMessage, name string) (map[string]json.RawMessage, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	trimmed := bytes.TrimSpace(raw)
	if bytes.Equal(trimmed, []byte("null")) {
		return nil, fmt.Errorf("%s cannot be null", name)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("%s must be an object", name)
	}
	return fields, nil
}

func integerField(raw json.RawMessage, name string) (int64, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return 0, fmt.Errorf("%s cannot be null", name)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var value interface{}
	if err := dec.Decode(&value); err != nil {
		return 0, err
	}
	number, ok := value.(json.Number)
	if !ok {
		return 0, errors.New("must be an integer")
	}
	return number.Int64()
}

func resourceConfigOutput(pool model.PoolConfig, timeouts model.TimeoutConfig, poolConfigVersion int) map[string]interface{} {
	return map[string]interface{}{
		"pool": map[string]interface{}{
			"max_open_conns":             pool.MaxOpenConns,
			"max_idle_conns":             pool.MaxIdleConns,
			"conn_max_lifetime_seconds":  int64(pool.ConnMaxLifetime / time.Second),
			"conn_max_idle_time_seconds": int64(pool.ConnMaxIdleTime / time.Second),
			"legacy_zero_semantics":      poolConfigVersion == 0 && (pool.MaxOpenConns == 0 || pool.MaxIdleConns == 0),
		},
		"timeouts": map[string]interface{}{
			"connect_timeout_seconds":       nullableSeconds(timeouts.ConnectTimeout),
			"default_query_timeout_seconds": int64(timeouts.DefaultQueryTimeout / time.Second),
			"max_query_timeout_seconds":     int64(timeouts.MaxQueryTimeout / time.Second),
		},
	}
}

func nullableSeconds(value time.Duration) interface{} {
	if value <= 0 {
		return nil
	}
	return int64(value / time.Second)
}
