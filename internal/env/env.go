package env

func Get(getenv func(string) string, name string) string {
	if v := getenv("AGENTFALL_" + name); v != "" {
		return v
	}
	return getenv("OBS_" + name)
}
