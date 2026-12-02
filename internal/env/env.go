// Package env reads agentfall's environment variables. Each setting is
// AGENTFALL_<NAME>; the older OBS_<NAME> spelling is still accepted.
package env

// Get returns $AGENTFALL_<name>, else $OBS_<name>. getenv is os.Getenv or an
// equivalent.
func Get(getenv func(string) string, name string) string {
	if v := getenv("AGENTFALL_" + name); v != "" {
		return v
	}
	return getenv("OBS_" + name)
}
