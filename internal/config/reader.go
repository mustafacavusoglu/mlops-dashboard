package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

// env collects every missing or invalid key so one startup error lists them all.
type env struct {
	missing  []string
	problems []string
}

// optionalList is a comma list that may be missing: a key added after a
// release, which a ConfigMap made for an older Template does not have.
func optionalList(key string) []string {
	var items []string
	for _, item := range strings.Split(os.Getenv(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

func (e *env) str(key string) string {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		e.missing = append(e.missing, key)
	}
	return value
}

func (e *env) duration(key string) time.Duration {
	value := e.str(key)
	if value == "" {
		return 0
	}
	d, err := time.ParseDuration(value)
	if err != nil || d <= 0 {
		e.fail("%s must be a positive duration, got %q", key, value)
	}
	return d
}

func (e *env) positiveInt(key string) int {
	value := e.str(key)
	if value == "" {
		return 0
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		e.fail("%s must be a positive integer, got %q", key, value)
	}
	return n
}

func (e *env) list(key string) []string {
	var items []string
	for _, item := range strings.Split(e.str(key), ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

// resource parses "group/version/resource"; the core group is written "/v1/pods".
func (e *env) resource(key string) schema.GroupVersionResource {
	value := e.str(key)
	if value == "" {
		return schema.GroupVersionResource{}
	}
	parts := strings.Split(value, "/")
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		e.fail("%s must look like group/version/resource, got %q", key, value)
		return schema.GroupVersionResource{}
	}
	return schema.GroupVersionResource{Group: parts[0], Version: parts[1], Resource: parts[2]}
}

func (e *env) fail(format string, args ...any) {
	e.problems = append(e.problems, fmt.Sprintf(format, args...))
}

func (e *env) err() error {
	var errs []error
	if len(e.missing) > 0 {
		errs = append(errs, fmt.Errorf("missing required settings: %s", strings.Join(e.missing, ", ")))
	}
	for _, problem := range e.problems {
		errs = append(errs, errors.New(problem))
	}
	return errors.Join(errs...)
}
