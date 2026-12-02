package env

import "testing"

func TestGetPrefersNewName(t *testing.T) {
	m := map[string]string{"OBS_X": "old"}
	get := func(k string) string { return m[k] }
	if Get(get, "X") != "old" {
		t.Fatal("legacy OBS_ name not read")
	}
	m["AGENTFALL_X"] = "new"
	if Get(get, "X") != "new" {
		t.Fatal("AGENTFALL_ name does not win")
	}
}
