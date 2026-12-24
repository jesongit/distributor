package schemas

import (
	"encoding/json"
	"os"
	"testing"
)

func TestCases(t *testing.T) {
	b, e := os.ReadFile("cases.json")
	if e != nil {
		t.Fatal(e)
	}
	var tests []struct {
		Kind  string
		Value json.RawMessage
		OK    bool
	}
	if e = json.Unmarshal(b, &tests); e != nil {
		t.Fatal(e)
	}
	for _, c := range tests {
		if e := Validate(c.Kind, c.Value); (e == nil) != c.OK {
			t.Fatal(c, e)
		}
	}
}
