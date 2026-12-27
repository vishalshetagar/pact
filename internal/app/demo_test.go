package app

import (
	"encoding/json"
	"testing"

	"github.com/vishalshetagar/pact/internal/demo"
	"github.com/vishalshetagar/pact/internal/project"
)

func TestDemoPlan(t *testing.T) {

	var p project.Plan
	must(t, json.Unmarshal([]byte(demo.Plan), &p))
	must(t, p.Validate())

}

func TestDemo(t *testing.T) { must(t, runDemo(t.Context())) }
