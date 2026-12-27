// Package demo creates disposable weather repositories for the demo and integration tests.
package demo

import (
	"context"
	"os"
	"path/filepath"

	"github.com/vishalshetagar/pact/internal/repository"
)

// Plan describes two independent edits followed by a verification task.
const Plan = `{"tasks":[
 {"id":"units","goal":"Convert Celsius to Fahrenheit","paths":["units.go"],"needs":[]},
 {"id":"range","goal":"Validate latitude","paths":["range.go"],"needs":[]},
 {"id":"checks","goal":"Test the integrated weather package","paths":[],"needs":["units","range"]}
]}`
const weatherTest = `package weather
import "testing"
func TestWeather(t *testing.T) {
 if fahrenheit(0)!=32 || fahrenheit(100)!=212 || !validLat(-90) || validLat(91) { t.Fatal("weather contracts failed") }
}
`

func Create(ctx context.Context, dir string) (repository.Repo, error) {
	r := repository.Repo{Dir: dir}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return r, err
	}
	for name, content := range map[string]string{"go.mod": "module weather\n\ngo 1.23\n", "weather_test.go": weatherTest, "plan.json": Plan} {
		if e := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); e != nil {
			return r, e
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.name", "pact demo"}, {"config", "user.email", "demo@pact.invalid"}, {"config", "commit.gpgsign", "false"}, {"add", "."}, {"commit", "-qm", "Weather plan"}} {
		if _, e := r.Git(ctx, "", nil, args...); e != nil {
			return r, e
		}
	}
	return r, nil
}
