package project

import (
	"testing"
)

func TestGraph(t *testing.T) {
	for _, tasks := range [][]Spec{
		{}, {{ID: "A", Goal: "x", Needs: []string{"B"}}},
		{{ID: "A", Goal: "x"}, {ID: "A", Goal: "y"}},
		{{ID: "A", Goal: "x", Needs: []string{"C"}}, {ID: "C", Goal: "z", Needs: []string{"A"}}},
		{{ID: "A", Goal: "x", Paths: []string{"../foo"}}},
	} {
		if (Plan{tasks}).Validate() == nil {
			t.Fatalf("accepted bad plan %+v", tasks)
		}
	}
}
